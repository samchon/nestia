package test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestCheckServeRetransformsOnlyAffectedFiles verifies that resident
// check-serve re-transforms only the reverse transitive closure of edited files
// while preserving cold-check diagnostics, ambient invalidation, and
// incremental compiler diagnostics.
//
// Re-running typia and @nestia/core transforms across every emitted file on a
// single-file watch edit defeats incremental watch latency. Caching per-file
// transform diagnostics and reverse reference/metadata edges skips unrelated
// files on leaf edits, re-analyzes dependents when a shared DTO changes, keeps
// cached diagnostics from untouched files, and falls back to every emitted file
// when an ambient global declaration changes.
//
//  1. Build a project with a shared DTO, a controller importing that DTO, an
//     independent controller, and an ambient global declaration file.
//  2. Run initial check-serve (3 transformed files, incrementalDiagnostics=true).
//  3. Edit only the independent controller (1 transformed file), then break the
//     shared DTO with an LLM-rejected tuple (2 transformed files, status 3 on
//     alpha), then edit the independent controller while alpha stays broken (1
//     transformed file, alpha error preserved), then fix the DTO (2 transformed
//     files, status 0), then edit a script, a global augmentation input and a UMD export
//     (all 3 files each). Save the unchanged DTO without advancing the Program.
//  4. Compare failing and recovered states against cold `check` for exact
//     status, stdout, and stderr equality.
//
// @evidence contracts/testing.md#behavioral-verification The check-serve dispatcher runs scripted cycles through RunWithIO and checks status, diagnostics, incremental work counts and cold-check parity.
// @evidence contracts/testing.md#independent-expectations The module import graph fixes which files depend on dto.ts (alpha.ts, not beta.ts), the LLM schema rejects tuple types independently of nestia's cache, ambient global files affect every module under TypeScript semantics, and one-shot check is the independent oracle for status and streams.
// @evidence contracts/testing.md#distinguishing-cases Initial full load, independent leaf edit, dependent DTO failure, untouched-file cached error preservation during an unrelated edit, dependent recovery, and ambient global full-pass fallback each assert a distinct transformedFiles count and outcome.
// @evidence contracts/testing.md#execution-ownership Go discovers this case in the core test module; check-serve and cold check run in-process through RunWithIO and RunWithOutput over a t.TempDir fixture without building binaries or launching ttsc.
func TestCheckServeRetransformsOnlyAffectedFiles(t *testing.T) {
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
	globalPath := filepath.Join(src, "global.d.ts")
	inputPath := filepath.Join(src, "input.d.ts")
	umdPath := filepath.Join(src, "umd.d.ts")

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
  public ping(): { ok: boolean } {
    return { ok: false };
  }
}
`
	betaV3 := `import { TypedRoute } from "@nestia/core";

export class BetaController {
  @TypedRoute.Get()
  public ping(): { ok: boolean; count: number } {
    return { ok: true, count: 1 };
  }
}
`
	globalV1 := "declare type AmbientTag = string;\n"
	globalV2 := "declare type AmbientTag = string | number;\n"
	writeFile(t, filepath.Join(src, "augment.d.ts"), "import type { Input } from './input.js'; declare global { type InputTag = Input; }\n")
	inputV1 := "export type Input = string;\n"
	umdV1 := "export as namespace Api; export const version: number;\n"
	writeFile(t, inputPath, inputV1)
	writeFile(t, umdPath, umdV1)

	writeFile(t, dtoPath, dtoValid)
	writeFile(t, alphaPath, alphaSource)
	writeFile(t, betaPath, betaV1)
	writeFile(t, globalPath, globalV1)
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
  "files": ["src/dto.ts", "src/alpha.ts", "src/beta.ts", "src/global.d.ts", "src/augment.d.ts", "src/umd.d.ts"]
}
`)

	pluginsJSON := `[{"name":"@nestia/core","stage":"transform","config":{"transform":"@nestia/core/lib/transform","validate":"assert","stringify":"assert","llm":true}}]`
	args := []string{"--cwd", root, "--tsconfig", "tsconfig.json", "--plugins-json", pluginsJSON}
	reqFor := func(file string) string {
		return `{"changed":["` + filepath.ToSlash(file) + `"]}`
	}

	replies := runCheckServeSession(t, args, []checkServeStep{
		{Request: `{}`},
		{Before: func() { writeFile(t, betaPath, betaV2) }, Request: reqFor(betaPath)},
		{Before: func() { writeFile(t, dtoPath, dtoTuple) }, Request: reqFor(dtoPath)},
		{Before: func() { writeFile(t, betaPath, betaV3) }, Request: reqFor(betaPath)},
		{Before: func() { writeFile(t, dtoPath, dtoValid) }, Request: reqFor(dtoPath)},
		{Before: func() { writeFile(t, globalPath, globalV2) }, Request: reqFor(globalPath)},
		{Before: func() { writeFile(t, inputPath, "export type Input = boolean;\n") }, Request: reqFor(inputPath)},
		{Before: func() { writeFile(t, umdPath, "export as namespace Api; export const version: string;\n") }, Request: reqFor(umdPath)},
		{Before: func() { writeFile(t, dtoPath, dtoValid) }, Request: reqFor(dtoPath)},
	})

	type wantCycle struct {
		status           int
		updates          int
		reused           bool
		transformedFiles int
	}
	wants := []wantCycle{
		{status: 0, updates: 0, reused: false, transformedFiles: 3},
		{status: 0, updates: 1, reused: true, transformedFiles: 1},
		{status: 3, updates: 2, reused: true, transformedFiles: 2},
		{status: 3, updates: 3, reused: true, transformedFiles: 1},
		{status: 0, updates: 4, reused: true, transformedFiles: 2},
		{status: 0, updates: 5, reused: true, transformedFiles: 3},
		{status: 0, updates: 6, reused: true, transformedFiles: 3},
		{status: 0, updates: 7, reused: true, transformedFiles: 3},
		{status: 0, updates: 8, reused: true, transformedFiles: 0},
	}
	for index, want := range wants {
		reply := replies[index]
		if reply.Status != want.status {
			t.Fatalf("reply %d status=%d want=%d\nstderr=%s", index, reply.Status, want.status, reply.Stderr)
		}
		mustReplyTelemetry(t, index, reply, 1, want.updates, want.reused)
		if !reply.Telemetry.IncrementalDiagnostics {
			t.Fatalf("reply %d expected incrementalDiagnostics=true", index)
		}
		if reply.Telemetry.TransformedFiles != want.transformedFiles {
			t.Errorf("reply %d transformedFiles=%d want=%d\nstderr=%s", index, reply.Telemetry.TransformedFiles, want.transformedFiles, reply.Stderr)
		}
	}
	if !strings.Contains(filepath.ToSlash(replies[2].Stderr), "src/alpha.ts") ||
		!strings.Contains(replies[2].Stderr, "LLM schema does not support tuple type.") {
		t.Fatalf("reply 2 missing alpha LLM tuple error:\n%s", replies[2].Stderr)
	}
	if replies[3].Stderr != replies[2].Stderr {
		t.Fatalf("reply 3 lost cached alpha error after unrelated beta edit:\ngot=%q\nwant=%q", replies[3].Stderr, replies[2].Stderr)
	}

	assertCold := func(index int) {
		t.Helper()
		out, errText, code := runCoreNative(append([]string{"check"}, args...))
		reply := replies[index]
		if code != reply.Status || out != reply.Stdout || errText != reply.Stderr {
			t.Fatalf("reply %d differs from cold check:\nresident=(%d,%q,%q)\ncold=(%d,%q,%q)",
				index, reply.Status, reply.Stdout, reply.Stderr, code, out, errText)
		}
	}
	assertCold(len(replies) - 1)
	// Restore the exact inputs from the failing DTO + betaV3 cycle.
	writeFile(t, dtoPath, dtoTuple)
	writeFile(t, globalPath, globalV1)
	writeFile(t, inputPath, inputV1)
	writeFile(t, umdPath, umdV1)
	assertCold(3)
}
