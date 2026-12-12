package test

import (
	"bytes"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/samchon/nestia/packages/core/native/transform"
)

// TestTransformServeInvalidatesOnConfigAndResolutionChanges verifies that
// resident `transform-serve` invalidates cached per-file outputs when
// `tsconfig.json` compiler options change, when module-resolution targets shift
// between existing Program files without `.ts` text edits, and when a cached
// failing file's `NESTIA_NATIVE_DEBUG_STACK` environment input changes.
//
// `transformProjectCache` skips unchanged `.ts` files across generations. If it
// only checks `NewLine` and file text, flipping `compilerOptions.strict` to
// false or redirecting a `paths` alias between two files already in the Program
// would silently replay stale output, and replaying a cached `@nestia/core`
// diagnostic would omit `NESTIA_NATIVE_DEBUG_STACK` from `environmentInputs` or
// miss stack-trace toggles.
//
//  1. Build a project with `@dto` mapped via `paths` to `dto_valid.ts` while
//     both `dto_valid.ts` and `dto_tuple.ts` belong to the Program, plus an
//     independent controller `beta.ts`.
//  2. Run `transform-serve` across five generations: initial valid config,
//     `strict: false` without `.ts` edits, restored `strict: true` with `@dto`
//     redirected to `dto_tuple.ts` (status 3), unrelated `beta.ts` edit while
//     `alpha.ts` stays cached-failing (checking `environmentInputs` parity),
//     and `NESTIA_NATIVE_DEBUG_STACK=1` toggle on the cached-failing file.
//  3. Compare failing and strict-mode envelopes against cold `transform` on the
//     same disk state and environment.
//
// @evidence contracts/testing.md#behavioral-verification The real transform-serve dispatcher runs five scripted generations through RunWithIO and compares status, TypeScript, Diagnostics, and EnvironmentInputs against cold one-shot transform.
// @evidence contracts/testing.md#independent-expectations TypeScript compilerOptions (`strict`, `paths`) independently govern strict-mode diagnostics and module-resolution targets, `NESTIA_NATIVE_DEBUG_STACK` independently controls diagnostic stacks and environment-input recording, and cold `transform` is the independent oracle.
// @evidence contracts/testing.md#distinguishing-cases Covers unchanged-source `strict: false` invalidation, unchanged-source `paths` resolution-target shift between existing members, cached-failure `environmentInputs` preservation across an unrelated edit, and environment-toggle invalidation.
// @evidence contracts/testing.md#execution-ownership Go discovers this case in the core test module; both `transform-serve` and one-shot `transform` run in-process via RunWithIO and RunWithOutput over a t.TempDir fixture.
func TestTransformServeInvalidatesOnConfigAndResolutionChanges(t *testing.T) {
	root := t.TempDir()
	src := filepath.Join(root, "src")
	if err := os.MkdirAll(src, 0o755); err != nil {
		t.Fatal(err)
	}
	writeCoreDeclarationPackage(t, root, `export namespace TypedRoute {
  function Get(): MethodDecorator;
}
`)
	dtoValidPath := filepath.Join(src, "dto_valid.ts")
	dtoTuplePath := filepath.Join(src, "dto_tuple.ts")
	alphaPath := filepath.Join(src, "alpha.ts")
	betaPath := filepath.Join(src, "beta.ts")
	tsconfigPath := filepath.Join(root, "tsconfig.json")

	writeFile(t, dtoValidPath, "export interface IPayload {\n  value: string;\n}\n")
	writeFile(t, dtoTuplePath, "export interface IPayload {\n  pair: [string, number];\n}\n")
	writeFile(t, alphaPath, `import { TypedRoute } from "@nestia/core";
import type { IPayload } from "@dto";

export class AlphaController {
  @TypedRoute.Get()
  public get(): IPayload {
    return {} as IPayload;
  }
}
`)
	betaV1 := `import { TypedRoute } from "@nestia/core";

export class BetaController {
  @TypedRoute.Get()
  public ping(): { ok: boolean } {
    return { ok: true };
  }
}
`
	betaV2 := `import { TypedRoute } from "@nestia/core";

export class BetaController {
  @TypedRoute.Get()
  public ping(): { ok: boolean; count: number } {
    return { ok: true, count: 1 };
  }
}
`
	writeFile(t, betaPath, betaV1)

	makeTSConfig := func(strict bool, dtoTarget string) string {
		strictLiteral := "true"
		if !strict {
			strictLiteral = "false"
		}
		return `{
  "compilerOptions": {
    "target": "ES2022",
    "module": "nodenext",
    "moduleResolution": "nodenext",
    "ignoreDeprecations": "6.0",
    "experimentalDecorators": true,
    "strict": ` + strictLiteral + `,
    "skipLibCheck": true,
    "rootDir": "src",
    "outDir": "dist",
    "paths": {
      "@dto": ["./src/` + dtoTarget + `"]
    }
  },
  "files": ["src/dto_valid.ts", "src/dto_tuple.ts", "src/alpha.ts", "src/beta.ts"]
}
`
	}

	cfgStrictValid := makeTSConfig(true, "dto_valid.ts")
	cfgNonStrictValid := makeTSConfig(false, "dto_valid.ts")
	cfgStrictTuple := makeTSConfig(true, "dto_tuple.ts")
	writeFile(t, tsconfigPath, cfgStrictValid)

	pluginsJSON := `[{"name":"@nestia/core","stage":"transform","config":{"transform":"@nestia/core/lib/transform","validate":"assert","stringify":"assert","llm":true}}]`
	transformArgs := []string{"--cwd", root, "--tsconfig", "tsconfig.json", "--plugins-json", pluginsJSON}

	encodeReq := func(nonce string, env map[string]*string) string {
		payload := map[string]any{
			"nonce": nonce,
			"args":  transformArgs,
		}
		if env != nil {
			payload["environment"] = env
		}
		raw, err := json.Marshal(payload)
		if err != nil {
			t.Fatal(err)
		}
		return string(raw)
	}
	one := "1"
	unsetEnv := map[string]*string{"NESTIA_NATIVE_DEBUG_STACK": nil}
	debugEnv := map[string]*string{"NESTIA_NATIVE_DEBUG_STACK": &one}

	steps := []checkServeStep{
		{Request: encodeReq("n1", unsetEnv)},
		{Before: func() { writeFile(t, tsconfigPath, cfgNonStrictValid) }, Request: encodeReq("n2", unsetEnv)},
		{Before: func() { writeFile(t, tsconfigPath, cfgStrictTuple) }, Request: encodeReq("n3", unsetEnv)},
		{Before: func() { writeFile(t, betaPath, betaV2) }, Request: encodeReq("n4", unsetEnv)},
		{Request: encodeReq("n5", debugEnv)},
	}

	var out, errOut bytes.Buffer
	code := transform.RunWithIO([]string{"transform-serve"}, &scriptedRequests{steps: steps}, &out, &errOut)
	if code != 0 {
		t.Fatalf("transform-serve exited %d\nstderr=%s", code, errOut.String())
	}

	type serveReply struct {
		Nonce  string `json:"ttscTransformServe"`
		Status int    `json:"status"`
		Stdout string `json:"stdout"`
	}
	var replies []serveReply
	dec := json.NewDecoder(&out)
	for {
		var r serveReply
		if err := dec.Decode(&r); err == io.EOF {
			break
		} else if err != nil {
			t.Fatalf("decode transform-serve reply: %v\nraw=%s", err, out.String())
		}
		replies = append(replies, r)
	}
	if len(replies) != 5 {
		t.Fatalf("got %d replies, want 5", len(replies))
	}

	type envelope struct {
		TypeScript        map[string]string  `json:"typescript"`
		Diagnostics       []map[string]any   `json:"diagnostics"`
		EnvironmentInputs map[string]*string `json:"environmentInputs"`
	}
	decodeEnv := func(label, raw string) envelope {
		t.Helper()
		var env envelope
		if err := json.Unmarshal([]byte(raw), &env); err != nil {
			t.Fatalf("%s invalid envelope JSON: %v\n%s", label, err, raw)
		}
		return env
	}

	if replies[0].Status != 0 {
		t.Fatalf("n1 status=%d want 0\n%s", replies[0].Status, replies[0].Stdout)
	}
	if replies[1].Status != 3 || !strings.Contains(replies[1].Stdout, "strict mode is required.") {
		t.Fatalf("n2 strict=false failed to invalidate cache: status=%d\n%s", replies[1].Status, replies[1].Stdout)
	}
	if replies[2].Status != 3 || !strings.Contains(replies[2].Stdout, "LLM schema does not support tuple type.") {
		t.Fatalf("n3 paths redirect failed to invalidate cache: status=%d\n%s", replies[2].Status, replies[2].Stdout)
	}

	// Verify n4 (beta edited while alpha cached-failing) matches cold transform
	// including EnvironmentInputs.
	writeFile(t, tsconfigPath, cfgStrictTuple)
	writeFile(t, betaPath, betaV2)
	t.Setenv("NESTIA_NATIVE_DEBUG_STACK", "")
	if err := os.Unsetenv("NESTIA_NATIVE_DEBUG_STACK"); err != nil {
		t.Fatal(err)
	}
	coldOut, coldErr, coldCode := runCoreNative(append([]string{"transform"}, transformArgs...))
	if coldCode != replies[3].Status {
		t.Fatalf("n4 status mismatch: resident=%d cold=%d\ncoldErr=%s", replies[3].Status, coldCode, coldErr)
	}
	got4 := decodeEnv("n4 resident", replies[3].Stdout)
	want4 := decodeEnv("n4 cold", coldOut)
	if !reflect.DeepEqual(got4.TypeScript, want4.TypeScript) {
		t.Fatalf("n4 TypeScript mismatch")
	}
	if !reflect.DeepEqual(got4.Diagnostics, want4.Diagnostics) {
		t.Fatalf("n4 Diagnostics mismatch:\ngot=%v\nwant=%v", got4.Diagnostics, want4.Diagnostics)
	}
	if !reflect.DeepEqual(got4.EnvironmentInputs, want4.EnvironmentInputs) {
		t.Fatalf("n4 EnvironmentInputs mismatch:\ngot=%v\nwant=%v", got4.EnvironmentInputs, want4.EnvironmentInputs)
	}

	// Verify n5 (NESTIA_NATIVE_DEBUG_STACK=1 toggled) invalidates cached alpha
	// diagnostic so it carries a stack trace and records the env value.
	got5 := decodeEnv("n5 resident", replies[4].Stdout)
	if replies[4].Status != 3 || len(got5.Diagnostics) == 0 {
		t.Fatalf("n5 expected failing diagnostics, got status=%d diags=%v", replies[4].Status, got5.Diagnostics)
	}
	msg5, _ := got5.Diagnostics[0]["messageText"].(string)
	if !strings.Contains(msg5, "goroutine ") {
		t.Fatalf("n5 missing debug stack after NESTIA_NATIVE_DEBUG_STACK=1 toggle:\n%s", msg5)
	}
	if got5.EnvironmentInputs["NESTIA_NATIVE_DEBUG_STACK"] == nil || *got5.EnvironmentInputs["NESTIA_NATIVE_DEBUG_STACK"] != "1" {
		t.Fatalf("n5 EnvironmentInputs missing NESTIA_NATIVE_DEBUG_STACK=1: %v", got5.EnvironmentInputs)
	}
}
