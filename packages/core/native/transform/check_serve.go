package transform

import (
	"bufio"
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/samchon/nestia/packages/core/native/plugin"
	"github.com/samchon/ttsc/packages/ttsc/driver"
	"github.com/samchon/ttsc/packages/ttsc/driver/residentmemory"
)

// checkServeRequest is one analysis watch cycle: the filesystem transitions
// since the previous cycle. Project, plugin and compiler options are fixed by
// the command line the host was started with.
type checkServeRequest struct {
	Invalidate bool     `json:"invalidate,omitempty"`
	Changed    []string `json:"changed,omitempty"`
	External   []string `json:"external,omitempty"`
}

// checkServeTelemetry reports how the resident Program served the cycle.
type checkServeTelemetry struct {
	PID            int  `json:"pid"`
	ProgramLoads   int  `json:"programLoads"`
	ProgramUpdates int  `json:"programUpdates"`
	Reused         bool `json:"reused"`
	// IncrementalDiagnostics reports that the resident Program carries per-file
	// semantic diagnostics to its next generation (samchon/ttsc#2011).
	IncrementalDiagnostics bool `json:"incrementalDiagnostics,omitempty"`
	// TransformedFiles counts emitted source files that actually ran through
	// typia and @nestia/core analysis transforms during this cycle.
	TransformedFiles int `json:"transformedFiles,omitempty"`
}

// checkServeResponse is one cycle's answer in ttsc's resident check protocol.
type checkServeResponse struct {
	Status    int                 `json:"status"`
	Stdout    string              `json:"stdout"`
	Stderr    string              `json:"stderr"`
	Telemetry checkServeTelemetry `json:"telemetry"`

	// ProgramFiles names the checked Program's files as the compiler names
	// them, default libraries under `bundled:///libs/`, so ttsc takes the
	// project's membership from it instead of listing the project again.
	ProgramFiles []string `json:"programFiles,omitempty"`

	// TypeScriptDiagnosticsReported acknowledges that Stderr holds the loaded
	// Program's complete TypeScript diagnostic batch, failing or not. Absent
	// when the cycle failed before a Program was reported.
	TypeScriptDiagnosticsReported bool `json:"typeScriptDiagnosticsReported,omitempty"`

	// Linked check adapters report the same workspace observations as a
	// standalone check. The launcher uses them for delegation and watching.
	WorkspaceOwner   string            `json:"workspaceOwner,omitempty"`
	WorkspaceConfigs []string          `json:"workspaceConfigs,omitempty"`
	WorkspaceInputs  map[string]string `json:"workspaceInputs,omitempty"`
}

// checkServeState owns at most one resident Program, its reload lending state,
// and its incremental per-file analysis transform cache.
//
// A Program stays resident only while answering a cycle cannot change its
// ASTs. typia's and core's transforms build their output through the emit
// context and leave the parsed sources intact, so they run on the resident
// Program every cycle, re-transforming only the files affected by each edit.
// Two things do not:
//
//   - A linked ProgramPlugin, such as the @nestia/sdk plugin a nestia v11
//     plugin list still names, rewrites the parsed sources before the
//     transforms run. A Program with any linked ProgramPlugin or mutating check
//     plugin is loaded fresh for every cycle and answered exactly as one-shot
//     `check` answers it. A driver.CheckingProgramPlugin does not lift this
//     here: its CheckProgram skips the mutation the transforms would otherwise
//     see after it.
//   - A contributor transform, such as the @nestia/sdk OperationMetadata pass
//     under NESTIA_SDK_TRANSFORM=1, prepends its decorator and import to the
//     source lists it is handed. A cycle that ran one closes the Program
//     without retiring it for lending, so the next cycle loads a fresh one.
type checkServeState struct {
	cwd      string
	tsconfig string
	outDir   string
	plan     plugin.Plan
	quiet    bool
	profile  bool
	session  *driver.Session
	// retired is the session apply dropped for a reload. The next load lends
	// its unchanged parsed files and incremental diagnostic state, then closes
	// it, mirroring ttsc's utility check-serve host.
	retired *driver.Session
	// analysis caches per-file typia/@nestia/core diagnostics and dependency
	// graphs for the resident Program so single-file edits only re-transform
	// affected files.
	analysis *analysisCache
	loads    int
	updates  int

	// answer is the response for the resident generation. A cycle that applies
	// no change and invalidates no external inputs returns it without
	// re-running diagnostics or transforms.
	answer *checkServeResponse
}

// runCheckServe is the resident analysis check for `ttsc --noEmit --watch`
// (samchon/ttsc#1864). It accepts check's arguments, reads one JSON request per
// line from stdin and writes one JSON response per request to stdout until
// stdin reaches EOF. Each response answers what a cold `check` of the same
// files answers, with the same status, stdout and stderr. Exit status 2
// reports a startup, read or response-write failure; check failures travel in
// each response.
func runCheckServe(args []string) int {
	fs, flags := newBuildFlags("check-serve")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	if *flags.emit || *flags.manifest != "" || *flags.observations != "" || *flags.provenance != "" {
		fmt.Fprintln(stderr, "ttsc-nestia check-serve: --emit, --manifest and the private result paths need an emitting build")
		return 2
	}
	plan, err := plugin.ParsePlan(*flags.plugins)
	if err != nil {
		fmt.Fprintf(stderr, "ttsc-nestia check-serve: %v\n", err)
		return 2
	}
	cwd, ok := resolveCWD("ttsc-nestia check-serve", *flags.cwd)
	if !ok {
		return 2
	}
	// Session keys Program paths against an absolute project directory.
	if cwd, err = filepath.Abs(cwd); err != nil {
		fmt.Fprintf(stderr, "ttsc-nestia check-serve: cwd: %v\n", err)
		return 2
	}
	state := &checkServeState{
		cwd:      cwd,
		tsconfig: *flags.tsconfig,
		outDir:   *flags.outDir,
		plan:     plan,
		quiet:    *flags.quiet && !*flags.verbose,
		profile:  os.Getenv("TTSC_NESTIA_PROFILE") != "",
	}
	defer state.close()
	memory := residentmemory.New(nil, residentmemory.IdlePeriod)
	defer memory.BeforeRequest()
	protocol, failures := stdout, stderr
	encoder := json.NewEncoder(protocol)
	reader := bufio.NewReader(stdin)
	for {
		raw, readErr := reader.ReadString('\n')
		if line := strings.TrimSpace(raw); line != "" {
			memory.BeforeRequest()
			if err := encoder.Encode(state.handle(line)); err != nil {
				fmt.Fprintf(failures, "ttsc-nestia check-serve: write error: %v\n", err)
				return 2
			}
			memory.AfterAnswer()
		}
		if readErr != nil {
			if readErr != io.EOF {
				fmt.Fprintf(failures, "ttsc-nestia check-serve: read error: %v\n", readErr)
				return 2
			}
			return 0
		}
	}
}

func (s *checkServeState) close() {
	if s.session != nil {
		_ = s.session.Close()
		s.session = nil
	}
	s.closeRetired()
	s.analysis = nil
	s.answer = nil
}

// retire moves the current clean resident Program to s.retired so the next
// fresh load can lend its unchanged parsed files and incremental diagnostics.
func (s *checkServeState) retire() {
	if s.session != nil {
		s.closeRetired()
		s.retired = s.session
		s.session = nil
	}
	s.analysis = nil
	s.answer = nil
}

func (s *checkServeState) closeRetired() {
	if s.retired != nil {
		_ = s.retired.Close()
		s.retired = nil
	}
}

// handle answers one request line. A panic drops the resident Program and is
// reported as Run reports it for a one-shot command.
func (s *checkServeState) handle(line string) (response checkServeResponse) {
	response = checkServeResponse{Status: 2}
	defer func() {
		if recovered := recover(); recovered != nil {
			s.close()
			var text bytes.Buffer
			WriteTypiaTransformDiagnostics(&text, []Diagnostic{{
				Code:    "nestia.internal.panic",
				Message: fmt.Sprintf("ttsc-nestia panicked: %v", recovered),
			}}, "")
			response = checkServeResponse{Status: 3, Stderr: text.String()}
		}
		response.Telemetry.PID = os.Getpid()
		response.Telemetry.ProgramLoads = s.loads
		response.Telemetry.ProgramUpdates = s.updates
	}()
	var req checkServeRequest
	if err := json.Unmarshal([]byte(line), &req); err != nil {
		response.Stderr = fmt.Sprintf("ttsc-nestia check-serve: invalid request: %v\n", err)
		return response
	}
	return s.check(s.apply(req))
}

// apply moves the resident Program to the request's filesystem state, or
// retires it when only a fresh load can: an invalidation, a path that is
// neither a Program member nor a declared external input, or a change that
// cannot be read. A retired clean Program still lends unchanged parsed files
// to the next load. It reports whether the Program kept its graph through
// every change.
func (s *checkServeState) apply(req checkServeRequest) bool {
	if req.Invalidate {
		s.retire()
		return false
	}
	if s.session == nil {
		return false
	}
	if len(req.External) != 0 {
		s.session.Program().InvalidateLinkedDiagnostics()
		s.answer = nil
	}
	external := map[string]struct{}{}
	for _, location := range req.External {
		if resolved, err := filepath.Abs(location); err == nil {
			external[programPathKey(s.session.Program(), resolved)] = struct{}{}
		}
	}
	reused := true
	for _, location := range req.Changed {
		resolved, err := filepath.Abs(location)
		if err != nil {
			s.retire()
			return false
		}
		resolved = filepath.Clean(resolved)
		// Contains, unlike Program.SourceFile, dispatches no linked hook.
		if !s.session.Contains(resolved) {
			if _, declared := external[programPathKey(s.session.Program(), resolved)]; declared {
				continue
			}
			s.retire()
			return false
		}
		content, err := os.ReadFile(resolved)
		if err != nil {
			s.retire()
			return false
		}
		previous := s.session.Program().TSProgram
		if s.session.Apply(resolved, string(content)) {
			s.updates++
			// An unchanged save keeps the current generation and its answer.
			if s.session.Program().TSProgram == previous {
				continue
			}
		} else {
			// UpdateProgram reconstructed the Program: a real load, not a reuse.
			s.loads++
			reused = false
		}
		s.answer = nil
	}
	return reused
}

// check answers the current Program as one-shot `check` does, loading it first
// when no resident Program survived apply. Package output is captured for the
// cycle so the answer travels in the response rather than on the protocol
// stream.
func (s *checkServeState) check(reused bool) (response checkServeResponse) {
	if s.session != nil && s.answer != nil {
		// Nothing the resident generation was built from changed, so a cold
		// check of the same files gives the same answer.
		cached := *s.answer
		cached.Telemetry.Reused = true
		cached.Telemetry.TransformedFiles = 0
		cached.Telemetry.IncrementalDiagnostics = s.session.Program().IncrementalDiagnostics()
		return cached
	}
	var out, errOut bytes.Buffer
	previousOut, previousErr := stdout, stderr
	stdout, stderr = &out, &errOut
	defer func() {
		stdout, stderr = previousOut, previousErr
		response.Stdout = out.String()
		response.Stderr = errOut.String()
		// Only a Program that stays resident keeps its answer; a contributor
		// run or a linked ProgramPlugin has already dropped it.
		if s.session != nil {
			answer := response
			s.answer = &answer
		}
	}()

	var prog *driver.Program
	linkedPlugins := func() error { return nil }
	if s.session == nil {
		overlay := driver.NewOverlayFS(driver.DefaultFS())
		var lendFrom *driver.Program
		if s.retired != nil {
			lendFrom = s.retired.Program()
		}
		loaded, diags, err := driver.LoadProgram(s.cwd, s.tsconfig, driver.LoadProgramOptions{
			ForceNoEmit:            true,
			OutDir:                 s.outDir,
			SemanticConfigPath:     os.Getenv(driver.SemanticConfigPathEnv),
			FS:                     overlay,
			IncrementalDiagnostics: true,
			// Do not set CheckLinkedPluginsOnly: whenever a linked ProgramPlugin
			// (including a CheckingProgramPlugin) is present, check-serve runs
			// ApplyLinkedPlugins so typia/core transforms observe the same AST
			// rewrites as one-shot check. Programs without any linked
			// ProgramPlugin (including non-mutating CheckDiagnostics plugins)
			// still borrow from LendFrom via pluginState.keepsASTs().
			LendFrom: lendFrom,
		})
		s.closeRetired()
		if err != nil {
			fmt.Fprintf(stderr, "ttsc-nestia build: %v\n", err)
			if loaded != nil {
				loaded.Close()
			}
			return checkServeResponse{Status: 2}
		}
		if len(diags) > 0 {
			driver.WritePrettyDiagnostics(stderr, diags, s.cwd)
		}
		if driver.CountErrors(diags) > 0 || loaded == nil {
			if loaded != nil {
				loaded.Close()
			}
			return checkServeResponse{Status: 2}
		}
		s.loads++
		reused = false
		prog = loaded
		if prog.HasLinkedProgramPlugins() {
			// Answered as one-shot check answers it, then discarded.
			defer prog.Close()
			linkedPlugins = prog.ApplyLinkedPlugins
		} else {
			s.session = driver.NewSessionFromProgram(s.cwd, overlay, prog)
			s.analysis = newAnalysisCache()
			linkedPlugins = prog.CheckLinkedPlugins
		}
	} else {
		prog = s.session.Program()
		// With no linked ProgramPlugin this reports only registration failures,
		// without the latch ApplyLinkedPlugins keeps across generations.
		linkedPlugins = prog.CheckLinkedPlugins
	}

	response = checkServeResponse{
		ProgramFiles:                  programFileNames(prog),
		TypeScriptDiagnosticsReported: true,
	}
	response.Telemetry.Reused = reused
	diags := prog.Diagnostics()
	if len(diags) > 0 {
		driver.WritePrettyDiagnostics(stderr, diags, s.cwd)
	}
	response.WorkspaceOwner, response.WorkspaceConfigs, response.WorkspaceInputs = prog.LinkedWorkspaceChecks()
	if driver.CountErrors(diags) > 0 {
		response.Status = 2
		response.Telemetry.IncrementalDiagnostics = s.session != nil && prog.IncrementalDiagnostics()
		return response
	}
	status, contributed, transformed := analyzeProgram(prog, analysisOptions{
		TSConfig: s.tsconfig, CWD: s.cwd, Plan: s.plan, Quiet: s.quiet, Profile: s.profile,
		Cache: s.analysis,
	}, linkedPlugins)
	response.Status = status
	response.Telemetry.TransformedFiles = transformed
	if contributed {
		// The contributor may have rewritten this Program's source ASTs in
		// place; close it without retiring so mutated ASTs are never lent.
		s.close()
	}
	response.Telemetry.IncrementalDiagnostics = s.session != nil && prog.IncrementalDiagnostics()
	return response
}

// programFileNames lists a Program's files as the compiler names them.
func programFileNames(prog *driver.Program) []string {
	if prog == nil || prog.TSProgram == nil {
		return nil
	}
	files := prog.TSProgram.SourceFiles()
	names := make([]string, 0, len(files))
	for _, file := range files {
		if file != nil {
			names = append(names, string(file.FileName()))
		}
	}
	return names
}
