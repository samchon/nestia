package linkedcheck_test

import (
	"bytes"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/samchon/nestia/packages/core/native/transform"
	"github.com/samchon/ttsc/packages/ttsc/driver"
)

func init() {
	driver.RegisterPlugin(linkedWorkspaceCheckProbe{})
}

// linkedWorkspaceCheckProbe is the sole driver.Plugin registered in this test
// package (position 0), implementing only CheckDiagnostics (no ProgramPlugin
// mutation) so check-serve keeps the Program resident.
type linkedWorkspaceCheckProbe struct{}

func (linkedWorkspaceCheckProbe) CheckDiagnostics(_ *driver.Program, ctx driver.PluginContext) []driver.Diagnostic {
	ruleFile := filepath.Join(ctx.Cwd, "workspace-rule.txt")
	raw, err := os.ReadFile(ruleFile)
	if err != nil {
		ctx.ReportWorkspaceChecks("", nil, map[string]string{ruleFile: "missing"})
		return []driver.Diagnostic{{
			Severity: driver.SeverityError,
			Message:  "probe: external rule missing",
		}}
	}
	mode := strings.TrimSpace(string(raw))
	peer := filepath.Join(ctx.Cwd, "peer", "tsconfig.json")
	switch mode {
	case "warn":
		ctx.ReportWorkspaceChecks(ctx.Tsconfig, []string{peer}, map[string]string{ruleFile: "file"})
		return []driver.Diagnostic{{
			Severity: driver.SeverityWarning,
			Message:  "probe: warning only",
		}}
	case "error":
		ctx.ReportWorkspaceChecks("", nil, map[string]string{ruleFile: "file"})
		return []driver.Diagnostic{{
			Severity: driver.SeverityError,
			Message:  "probe: external rule failed",
		}}
	default:
		ctx.ReportWorkspaceChecks(ctx.Tsconfig, []string{peer}, map[string]string{ruleFile: "file"})
		return nil
	}
}

type scriptedStep struct {
	before  func()
	request string
}

type scriptedReader struct {
	steps []scriptedStep
	next  int
}

func (r *scriptedReader) Read(p []byte) (int, error) {
	if r.next >= len(r.steps) {
		return 0, io.EOF
	}
	step := r.steps[r.next]
	r.next++
	if step.before != nil {
		step.before()
	}
	return copy(p, step.request+"\n"), nil
}

type linkedCheckServeReply struct {
	Status    int    `json:"status"`
	Stdout    string `json:"stdout"`
	Stderr    string `json:"stderr"`
	Telemetry struct {
		PID                    int  `json:"pid"`
		ProgramLoads           int  `json:"programLoads"`
		ProgramUpdates         int  `json:"programUpdates"`
		Reused                 bool `json:"reused"`
		IncrementalDiagnostics bool `json:"incrementalDiagnostics"`
		TransformedFiles       int  `json:"transformedFiles"`
	} `json:"telemetry"`
	WorkspaceOwner   string            `json:"workspaceOwner"`
	WorkspaceConfigs []string          `json:"workspaceConfigs"`
	WorkspaceInputs  map[string]string `json:"workspaceInputs"`
}

func writeFixtureFile(t *testing.T, target, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
		t.Fatalf("mkdir %s: %v", target, err)
	}
	if err := os.WriteFile(target, []byte(content), 0o644); err != nil {
		t.Fatalf("write %s: %v", target, err)
	}
}

// TestCheckServeForwardsWarningsExternalInvalidationAndWorkspaceChecks verifies
// that check-serve and one-shot check succeed on warning-only diagnostics via
// driver.CountErrors, invalidate linked diagnostics when req.External changes
// without reloading or re-transforming unaffected files, and forward
// LinkedWorkspaceChecks fields in the response.
//
// In ttsc 0.40+, linked checks run on the same Program and can emit warnings
// alongside workspace delegation metadata. Treating len(diags) > 0 as failure
// broke warning-only runs, and failing to clear cached answers or call
// InvalidateLinkedDiagnostics on req.External served stale results after
// external config edits.
//
//  1. Configure a valid TypedRoute project with the registered linked check
//     probe and set its external rule file to "warn".
//  2. Run check-serve: assert status 0, warning text on stderr, forwarded
//     workspaceOwner/workspaceConfigs/workspaceInputs, and incrementalDiagnostics.
//  3. Switch the external rule file to "error" and send req.External: assert
//     status 2 on the same Program (loads=1, updates=0, reused=true,
//     transformedFiles=0) with cleared workspace delegation.
//  4. Switch the external rule file to "ok", varying the file name's case
//     where the file system resolves both spellings. Assert
//     status 0, transformedFiles=0, and restored workspace delegation; also
//     verify one-shot check succeeds on warning-only diagnostics.
//
// @evidence contracts/testing.md#behavioral-verification The real check-serve and check dispatchers run with a registered driver.CheckDiagnostics plugin over a temporary project and assert status, stderr, workspace delegation fields, and residency counters across warning, error, and clean external states.
// @evidence contracts/testing.md#independent-expectations The probe's external rule file independently dictates warning, error, and clean outcomes plus workspace delegation paths; ttsc's check-serve protocol requires warnings to exit 0 and external changes to invalidate linked checks without reloading the Program.
// @evidence contracts/testing.md#distinguishing-cases Warning-only success (status 0), external-triggered error (status 2 with cleared delegation), external-triggered recovery (status 0 with zero re-transformed files), and one-shot warning-only parity are distinct cases.
// @evidence contracts/testing.md#execution-ownership Go discovers this case in the core test module's isolated linkedcheck subpackage so the non-mutating check probe owns registration position 0 without disturbing ProgramPlugin positions in the parent test package; t.Setenv scopes activation and t.TempDir owns the fixture.
func TestCheckServeForwardsWarningsExternalInvalidationAndWorkspaceChecks(t *testing.T) {
	root := t.TempDir()
	writeFixtureFile(t, filepath.Join(root, "node_modules/@nestia/core/package.json"), `{"name":"@nestia/core","types":"index.d.ts"}`)
	writeFixtureFile(t, filepath.Join(root, "node_modules/@nestia/core/index.d.ts"), `export namespace TypedRoute {
  function Get(): MethodDecorator;
}
`)
	writeFixtureFile(t, filepath.Join(root, "src/main.ts"), `import { TypedRoute } from "@nestia/core";

export class HealthController {
  @TypedRoute.Get()
  public ok(): { value: string } {
    return { value: "ok" };
  }
}
`)
	writeFixtureFile(t, filepath.Join(root, "tsconfig.json"), `{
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
  "files": ["src/main.ts"]
}
`)
	ruleFile := filepath.Join(root, "workspace-rule.txt")
	peer := filepath.Join(root, "peer", "tsconfig.json")
	writeFixtureFile(t, peer, "{}\n")
	writeFixtureFile(t, ruleFile, "warn\n")

	t.Setenv("TTSC_LINKED_CHECK_DIAGNOSTICS", "1")
	t.Setenv("TTSC_LINKED_PLUGINS_JSON", `[{"name":"workspace-probe","stage":"check"}]`)

	pluginsJSON := `[{"name":"@nestia/core","stage":"transform","config":{"transform":"@nestia/core/lib/transform","validate":"assert","stringify":"assert"}}]`
	args := []string{"--cwd", root, "--tsconfig", "tsconfig.json", "--plugins-json", pluginsJSON}
	externalRequest := func(changed string) string {
		return `{"changed":["` + filepath.ToSlash(changed) + `"],"external":["` + filepath.ToSlash(ruleFile) + `"]}`
	}
	recoveryPath := filepath.Join(root, "WORKSPACE-RULE.TXT")
	if _, err := os.Stat(recoveryPath); os.IsNotExist(err) {
		recoveryPath = ruleFile
	} else if err != nil {
		t.Fatal(err)
	}

	var out, errOut bytes.Buffer
	code := transform.RunWithIO(append([]string{"check-serve"}, args...), &scriptedReader{
		steps: []scriptedStep{
			{request: `{}`},
			{before: func() { writeFixtureFile(t, ruleFile, "error\n") }, request: externalRequest(ruleFile)},
			{before: func() { writeFixtureFile(t, ruleFile, "ok\n") }, request: externalRequest(recoveryPath)},
		},
	}, &out, &errOut)
	if code != 0 {
		t.Fatalf("check-serve exited %d\nstderr=%s", code, errOut.String())
	}

	var replies []linkedCheckServeReply
	dec := json.NewDecoder(&out)
	for {
		var reply linkedCheckServeReply
		if err := dec.Decode(&reply); err == io.EOF {
			break
		} else if err != nil {
			t.Fatalf("decode reply: %v\nraw=%s", err, out.String())
		}
		replies = append(replies, reply)
	}
	if len(replies) != 3 {
		t.Fatalf("got %d replies, want 3", len(replies))
	}

	// Cycle 0: warning-only succeeds (status 0) and forwards workspace checks.
	if replies[0].Status != 0 {
		t.Fatalf("warning cycle status=%d want 0\nstderr=%s", replies[0].Status, replies[0].Stderr)
	}
	if !strings.Contains(replies[0].Stderr, "probe: warning only") {
		t.Fatalf("warning cycle missing warning text:\n%s", replies[0].Stderr)
	}
	if replies[0].Telemetry.ProgramLoads != 1 || replies[0].Telemetry.ProgramUpdates != 0 || replies[0].Telemetry.Reused {
		t.Fatalf("warning cycle telemetry=%+v", replies[0].Telemetry)
	}
	if !replies[0].Telemetry.IncrementalDiagnostics {
		t.Fatal("warning cycle expected incrementalDiagnostics=true")
	}
	if replies[0].Telemetry.TransformedFiles != 1 {
		t.Fatalf("warning cycle transformedFiles=%d want 1", replies[0].Telemetry.TransformedFiles)
	}
	if replies[0].WorkspaceOwner == "" || !slices.Equal(replies[0].WorkspaceConfigs, []string{peer}) || replies[0].WorkspaceInputs[ruleFile] != "file" {
		t.Fatalf("warning cycle workspace delegation = owner:%q configs:%v inputs:%v", replies[0].WorkspaceOwner, replies[0].WorkspaceConfigs, replies[0].WorkspaceInputs)
	}

	// Cycle 1: external edit invalidates linked diagnostics without reloading.
	if replies[1].Status != 2 || !strings.Contains(replies[1].Stderr, "probe: external rule failed") {
		t.Fatalf("error cycle status=%d stderr=%q", replies[1].Status, replies[1].Stderr)
	}
	if replies[1].Telemetry.ProgramLoads != 1 || replies[1].Telemetry.ProgramUpdates != 0 || !replies[1].Telemetry.Reused {
		t.Fatalf("error cycle telemetry=%+v", replies[1].Telemetry)
	}
	if replies[1].Telemetry.TransformedFiles != 0 {
		t.Fatalf("error cycle transformedFiles=%d want 0", replies[1].Telemetry.TransformedFiles)
	}
	if replies[1].WorkspaceOwner != "" || len(replies[1].WorkspaceConfigs) != 0 {
		t.Fatalf("error cycle should clear workspace delegation: owner=%q configs=%v", replies[1].WorkspaceOwner, replies[1].WorkspaceConfigs)
	}

	// Cycle 2: external recovery succeeds without re-transforming unaffected files.
	if replies[2].Status != 0 || replies[2].Stderr != "" {
		t.Fatalf("recovery cycle status=%d stderr=%q", replies[2].Status, replies[2].Stderr)
	}
	if replies[2].Telemetry.ProgramLoads != 1 || replies[2].Telemetry.ProgramUpdates != 0 || !replies[2].Telemetry.Reused {
		t.Fatalf("recovery cycle telemetry=%+v", replies[2].Telemetry)
	}
	if replies[2].Telemetry.TransformedFiles != 0 {
		t.Fatalf("recovery cycle transformedFiles=%d want 0", replies[2].Telemetry.TransformedFiles)
	}
	if !slices.Equal(replies[2].WorkspaceConfigs, []string{peer}) {
		t.Fatalf("recovery cycle missing restored workspaceConfigs: %v", replies[2].WorkspaceConfigs)
	}

	// One-shot check also succeeds on warning-only diagnostics.
	writeFixtureFile(t, ruleFile, "warn\n")
	var coldOut, coldErr bytes.Buffer
	coldCode := transform.RunWithOutput(append([]string{"check"}, args...), &coldOut, &coldErr)
	if coldCode != 0 || !strings.Contains(coldErr.String(), "probe: warning only") {
		t.Fatalf("one-shot check warning-only code=%d stderr=%q", coldCode, coldErr.String())
	}
}
