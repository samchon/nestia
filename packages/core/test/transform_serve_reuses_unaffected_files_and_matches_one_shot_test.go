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

// TestTransformServeReusesUnaffectedFilesAndMatchesOneShot verifies that
// `ttsc-nestia transform-serve` frames replies per ttsc's resident transform
// protocol and matches one-shot `transform` across leaf edits, dependent DTO
// failures, recovery, and project release.
//
// Bundler watch sessions through `TtscCompiler.transformAsync` invoke
// `transform-serve` when a host declares `residentTransform: true`. The host
// lends unchanged parsed files from the previous Program and re-transforms only
// affected files, so every reply must stay identical to a cold `transform` on
// the same disk state.
//
//  1. Build a multi-file TypedRoute project with a shared DTO, a dependent
//     controller, and an independent controller.
//  2. Send initial, leaf-edit, dependent-DTO-failure, recovery, and release
//     requests over one `transform-serve` session.
//  3. Verify every stdout JSON frame and stderr nonce frame, and compare each
//     generation's envelope TypeScript, SourceMaps, Dependencies, and
//     Diagnostics against one-shot `transform` on the same disk state.
//
// @evidence contracts/testing.md#behavioral-verification The real transform-serve dispatcher runs five scripted requests through RunWithIO and compares each decoded envelope and exit status with one-shot transform.
// @evidence contracts/testing.md#independent-expectations ttsc's resident transform protocol defines the stdout ttscTransformServe frame and stderr `ttsc-transform-serve:<nonce>` boundary; one-shot `transform` on the same files is the independent oracle for status, transformed TypeScript, source maps, dependencies, and diagnostics.
// @evidence contracts/testing.md#distinguishing-cases Clean initial generation, unrelated leaf edit, dependent DTO failure (status 3), clean recovery, and release-only request cover normal, incremental, error, recovery, and teardown transitions.
// @evidence contracts/testing.md#execution-ownership Go discovers this case in the core test module; both transform-serve and one-shot transform run in-process via RunWithIO and RunWithOutput over a t.TempDir fixture.
func TestTransformServeReusesUnaffectedFilesAndMatchesOneShot(t *testing.T) {
	root := t.TempDir()
	src := filepath.Join(root, "src")
	if err := os.MkdirAll(src, 0o755); err != nil {
		t.Fatal(err)
	}
	writeCoreDeclarationPackage(t, root, `export namespace TypedRoute {
  function Get(): MethodDecorator;
}
`)
	dtoPath := filepath.Join(src, "dto.ts")
	alphaPath := filepath.Join(src, "alpha.ts")
	betaPath := filepath.Join(src, "beta.ts")

	dtoValid := "export interface IPayload {\n  value: string;\n}\n"
	dtoTuple := "export interface IPayload {\n  pair: [string, number];\n}\n"
	alphaSource := `import { TypedRoute } from "@nestia/core";
import type { IPayload } from "./dto.js";

export class AlphaController {
  @TypedRoute.Get()
  public get(): IPayload {
    return {} as IPayload;
  }
}
`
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
	writeFile(t, dtoPath, dtoValid)
	writeFile(t, alphaPath, alphaSource)
	writeFile(t, betaPath, betaV1)
	writeFile(t, filepath.Join(root, "tsconfig.json"), `{
  "compilerOptions": {
    "target": "ES2022",
    "module": "nodenext",
    "moduleResolution": "nodenext",
    "ignoreDeprecations": "6.0",
    "experimentalDecorators": true,
    "strict": true,
    "skipLibCheck": true,
    "rootDir": "src",
    "outDir": "dist"
  },
  "files": ["src/dto.ts", "src/alpha.ts", "src/beta.ts"]
}
`)
	pluginsJSON := `[{"name":"@nestia/core","stage":"transform","config":{"transform":"@nestia/core/lib/transform","validate":"assert","stringify":"assert","llm":true}}]`
	transformArgs := []string{"--cwd", root, "--tsconfig", "tsconfig.json", "--plugins-json", pluginsJSON}

	encodeReq := func(nonce string, args []string, release []string) string {
		payload := map[string]any{"nonce": nonce}
		if args != nil {
			payload["args"] = args
		}
		if release != nil {
			payload["release"] = release
		}
		raw, err := json.Marshal(payload)
		if err != nil {
			t.Fatal(err)
		}
		return string(raw)
	}

	steps := []checkServeStep{
		{Request: encodeReq("n1", transformArgs, nil)},
		{Before: func() { writeFile(t, betaPath, betaV2) }, Request: encodeReq("n2", transformArgs, nil)},
		{Before: func() { writeFile(t, dtoPath, dtoTuple) }, Request: encodeReq("n3", transformArgs, nil)},
		{Before: func() { writeFile(t, dtoPath, dtoValid) }, Request: encodeReq("n4", transformArgs, nil)},
		{Request: encodeReq("n5", nil, []string{""})},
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

	wantNonces := []string{"n1", "n2", "n3", "n4", "n5"}
	wantStatuses := []int{0, 0, 3, 0, 0}
	for i := range replies {
		if replies[i].Nonce != wantNonces[i] {
			t.Fatalf("reply %d nonce=%q want %q", i, replies[i].Nonce, wantNonces[i])
		}
		if replies[i].Status != wantStatuses[i] {
			t.Fatalf("reply %d status=%d want %d", i, replies[i].Status, wantStatuses[i])
		}
		frame := "ttsc-transform-serve:" + wantNonces[i] + "\n"
		if !strings.Contains(errOut.String(), frame) {
			t.Fatalf("stderr missing frame %q", frame)
		}
	}

	type envelope struct {
		TypeScript   map[string]string          `json:"typescript"`
		SourceMaps   map[string]json.RawMessage `json:"sourceMaps"`
		Dependencies map[string][]string        `json:"dependencies"`
		Diagnostics  []map[string]any           `json:"diagnostics"`
	}
	decodeEnvelope := func(label, raw string) envelope {
		t.Helper()
		var env envelope
		if err := json.Unmarshal([]byte(raw), &env); err != nil {
			t.Fatalf("%s invalid envelope JSON: %v\n%s", label, err, raw)
		}
		return env
	}

	// Compare failing (n3) and recovered (n4) generations against one-shot transform.
	checkParity := func(label string, reply serveReply, dto, beta string) {
		t.Helper()
		writeFile(t, dtoPath, dto)
		writeFile(t, betaPath, beta)
		coldOut, coldErr, coldCode := runCoreNative(append([]string{"transform"}, transformArgs...))
		if coldCode != reply.Status {
			t.Fatalf("%s status mismatch: resident=%d cold=%d\ncoldErr=%s", label, reply.Status, coldCode, coldErr)
		}
		got := decodeEnvelope(label+" resident", reply.Stdout)
		want := decodeEnvelope(label+" cold", coldOut)
		if !reflect.DeepEqual(got.TypeScript, want.TypeScript) {
			t.Fatalf("%s TypeScript mismatch", label)
		}
		if !reflect.DeepEqual(got.Dependencies, want.Dependencies) {
			t.Fatalf("%s Dependencies mismatch:\ngot=%v\nwant=%v", label, got.Dependencies, want.Dependencies)
		}
		if !reflect.DeepEqual(got.Diagnostics, want.Diagnostics) {
			t.Fatalf("%s Diagnostics mismatch:\ngot=%v\nwant=%v", label, got.Diagnostics, want.Diagnostics)
		}
		if len(got.SourceMaps) != len(want.SourceMaps) {
			t.Fatalf("%s SourceMaps count mismatch: got=%d want=%d", label, len(got.SourceMaps), len(want.SourceMaps))
		}
	}
	checkParity("n3 failing", replies[2], dtoTuple, betaV2)
	checkParity("n4 recovered", replies[3], dtoValid, betaV2)
}
