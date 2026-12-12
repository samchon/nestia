package transform

import (
	"bufio"
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"strings"

	shimcompiler "github.com/microsoft/typescript-go/shim/compiler"
	"github.com/samchon/ttsc/packages/ttsc/driver"
	"github.com/samchon/ttsc/packages/ttsc/driver/residentcwd"
	"github.com/samchon/ttsc/packages/ttsc/driver/residentmemory"
)

// transformServeRequest asks the resident transform host for one generation:
// the answer one `transform` run would give at this moment. A request without
// Args only releases the projects Release names and answers an empty success.
type transformServeRequest struct {
	Nonce       string             `json:"nonce"`
	Args        []string           `json:"args"`
	Environment map[string]*string `json:"environment,omitempty"`
	Project     string             `json:"project,omitempty"`
	Cwd         string             `json:"cwd,omitempty"`
	Release     []string           `json:"release,omitempty"`
}

// transformServeResponse is a generation's answer on standard output in ttsc's
// resident transform protocol.
type transformServeResponse struct {
	Nonce  string `json:"ttscTransformServe"`
	Status int    `json:"status"`
	Stdout string `json:"stdout"`
}

func transformServeStderrFrame(nonce string) string {
	return "ttsc-transform-serve:" + nonce + "\n"
}

// transformServeState holds per-project lendable Programs and incremental
// per-file source-to-source transform caches across generations.
type transformServeState struct {
	committed   map[string]*driver.Program
	caches      map[string]*transformProjectCache
	parsedFiles *shimcompiler.ParsedFileCache
	directory   string
	current     string
}

// runTransformServe is the resident form of `ttsc-nestia transform`, speaking
// ttsc's newline-delimited `transform-serve` protocol. Each generation lends
// unchanged parsed files and incremental diagnostics from its previous Program
// and re-transforms only files affected by the edit.
func runTransformServe(args []string) int {
	if len(args) != 0 {
		fmt.Fprintf(stderr, "ttsc-nestia transform-serve: unexpected arguments %q; each request carries its own\n", args)
		return 2
	}
	directory, err := os.Getwd()
	if err != nil {
		fmt.Fprintf(stderr, "ttsc-nestia transform-serve: cwd: %v\n", err)
		return 2
	}
	state := &transformServeState{
		committed: make(map[string]*driver.Program),
		caches:    make(map[string]*transformProjectCache),
		directory: directory,
		current:   directory,
	}
	defer state.close()
	memory := residentmemory.New(nil, residentmemory.IdlePeriod)
	defer memory.BeforeRequest()
	protocol, errOut := stdout, stderr
	encoder := json.NewEncoder(protocol)
	reader := bufio.NewReader(stdin)
	for {
		raw, readErr := reader.ReadString('\n')
		if line := strings.TrimSpace(raw); line != "" {
			var request transformServeRequest
			if decodeErr := json.Unmarshal([]byte(line), &request); decodeErr != nil || request.Nonce == "" {
				fmt.Fprintf(errOut, "ttsc-nestia transform-serve: invalid request: %q\n", line)
				return 2
			}
			memory.BeforeRequest()
			if answerErr := state.answer(request, encoder, errOut); answerErr != nil {
				fmt.Fprintf(errOut, "ttsc-nestia transform-serve: %v\n", answerErr)
				return 2
			}
			memory.AfterAnswer()
		}
		if readErr != nil {
			if readErr != io.EOF {
				fmt.Fprintf(errOut, "ttsc-nestia transform-serve: read error: %v\n", readErr)
				return 2
			}
			return 0
		}
	}
}

func (s *transformServeState) answer(request transformServeRequest, encoder *json.Encoder, errOut io.Writer) error {
	for _, project := range request.Release {
		s.release(project)
	}
	status, envelope := 0, ""
	if request.Args != nil {
		directory, err := residentcwd.Resolve(s.directory, request.Cwd, func() error { return s.enter(s.directory) })
		if err == nil && (request.Cwd != "" || directory != s.current) {
			err = s.enter(directory)
		}
		if err != nil {
			if _, writeErr := fmt.Fprintf(errOut, "ttsc-nestia transform-serve: %v\n", err); writeErr != nil {
				return fmt.Errorf("write error: %w", writeErr)
			}
			status = 2
		} else {
			restore, envErr := applyTransformRequestEnvironment(request.Environment)
			if envErr != nil {
				return envErr
			}
			status, envelope = s.transform(request.Project, request.Args, errOut)
			restore()
		}
	}
	if _, err := io.WriteString(errOut, transformServeStderrFrame(request.Nonce)); err != nil {
		return fmt.Errorf("write error: %w", err)
	}
	if err := encoder.Encode(transformServeResponse{Nonce: request.Nonce, Status: status, Stdout: envelope}); err != nil {
		return fmt.Errorf("write error: %w", err)
	}
	return nil
}

func (s *transformServeState) enter(directory string) error {
	if err := os.Chdir(directory); err != nil {
		return fmt.Errorf("cwd: %w", err)
	}
	s.current = directory
	return nil
}

func (s *transformServeState) transform(project string, args []string, errOut io.Writer) (status int, envelope string) {
	var out bytes.Buffer
	previousOut, previousErr := stdout, stderr
	stdout, stderr = &out, errOut
	defer func() {
		stdout, stderr = previousOut, previousErr
		if recovered := recover(); recovered != nil {
			s.release(project)
			WriteTypiaTransformDiagnostics(errOut, []Diagnostic{{
				Code:    "nestia.internal.panic",
				Message: fmt.Sprintf("ttsc-nestia panicked: %v", recovered),
			}}, "")
			status = 3
			envelope = ""
		}
	}()

	cache := s.caches[project]
	if cache == nil {
		cache = newTransformProjectCache()
		s.caches[project] = cache
	}
	opts := transformRunOptions{
		lendFrom:               s.committed[project],
		incrementalDiagnostics: true,
		cache:                  cache,
	}
	if project != "" {
		if s.parsedFiles == nil {
			s.parsedFiles = shimcompiler.NewParsedFileCache()
		}
		opts.parsedFiles = s.parsedFiles
	}
	status, prog, lendable := runTransformWithOptions(args, opts)
	if prog != nil {
		_ = prog.PublishCompilationSnapshot()
		s.commit(project, prog, lendable)
	}
	return status, out.String()
}

func (s *transformServeState) commit(project string, prog *driver.Program, lendable bool) {
	if prev, ok := s.committed[project]; ok {
		_ = prev.Close()
		delete(s.committed, project)
	}
	if lendable {
		_ = prog.ReleaseContentMappers()
		s.committed[project] = prog
		return
	}
	_ = prog.Close()
	delete(s.caches, project)
}

func (s *transformServeState) release(project string) {
	if prog, ok := s.committed[project]; ok {
		_ = prog.Close()
		delete(s.committed, project)
	}
	delete(s.caches, project)
}

func (s *transformServeState) close() {
	for project := range s.committed {
		s.release(project)
	}
	s.caches = nil
	s.parsedFiles = nil
}

func applyTransformRequestEnvironment(environment map[string]*string) (func(), error) {
	type previous struct {
		name    string
		value   string
		existed bool
	}
	var saved []previous
	restore := func() {
		for index := len(saved) - 1; index >= 0; index-- {
			entry := saved[index]
			if entry.existed {
				_ = os.Setenv(entry.name, entry.value)
			} else {
				_ = os.Unsetenv(entry.name)
			}
		}
	}
	for name, value := range environment {
		old, existed := os.LookupEnv(name)
		saved = append(saved, previous{name: name, value: old, existed: existed})
		var err error
		if value == nil {
			err = os.Unsetenv(name)
		} else {
			err = os.Setenv(name, *value)
		}
		if err != nil {
			restore()
			return nil, fmt.Errorf("invalid request environment %q: %w", name, err)
		}
	}
	return restore, nil
}
