package transform

import (
	"strings"

	shimast "github.com/microsoft/typescript-go/shim/ast"
	shimcompiler "github.com/microsoft/typescript-go/shim/compiler"
	shimprinter "github.com/microsoft/typescript-go/shim/printer"
	shimtspath "github.com/microsoft/typescript-go/shim/tspath"
	"github.com/samchon/nestia/packages/core/native/plugin"
	"github.com/samchon/ttsc/packages/ttsc/driver"
	schemametadata "github.com/samchon/typia/packages/typia/native/core/schemas/metadata"
)

// programFileSnapshot records one non-bundled Program source file from the last
// completed incremental transform pass so the next generation can detect edits
// in O(1) via SourceFile pointer identity (falling back to text comparison) and
// build reverse dependency edges without re-querying unchanged files.
type programFileSnapshot struct {
	file          *shimast.SourceFile
	text          string
	refs          []string
	affectsGlobal bool
}

// incrementalFileGraph tracks non-bundled Program source snapshots across
// resident generations and computes the reverse transitive closure of edited
// files over both the compiler's `GetReferencedFilePaths` graph and recorded
// per-file metadata dependencies. Shared by `analysisCache` (`check-serve`) and
// `transformProjectCache` (`transform-serve`).
type incrementalFileGraph struct {
	initialized bool
	allFiles    map[string]programFileSnapshot
}

func newIncrementalFileGraph() incrementalFileGraph {
	return incrementalFileGraph{
		allFiles: map[string]programFileSnapshot{},
	}
}

func (g *incrementalFileGraph) reset() {
	g.initialized = false
	g.allFiles = map[string]programFileSnapshot{}
}

// selectAffected computes which target files must be re-transformed for prog.
//
// Parameters:
//   - currentFiles: all non-bundled Program source files keyed by programPathKey.
//   - targetFiles: the ordered subset of files that produce cached outputs/diagnostics.
//   - extraChanged: optional set of path keys whose resolved references or external
//     inputs changed even if their SourceFile text stayed identical.
//   - visitCachedDeps: iterates every cached file's recorded metadata dependencies.
//   - needsRun: reports whether a target file has no cached record, an unbounded
//     dependency, or another per-file invalidation condition.
func (g *incrementalFileGraph) selectAffected(
	prog *driver.Program,
	currentFiles map[string]*shimast.SourceFile,
	targetFiles []*shimast.SourceFile,
	extraChanged map[string]bool,
	visitCachedDeps func(visit func(fileKey string, deps map[string]struct{})),
	needsRun func(fileKey string) bool,
) (affected map[string]bool, changed map[string]bool, freshRefs map[string][]string, fullPass bool) {
	if !g.initialized || len(currentFiles) != len(g.allFiles) {
		return nil, nil, nil, true
	}
	changed = map[string]bool{}
	for key, sf := range currentFiles {
		prev, ok := g.allFiles[key]
		if !ok {
			return nil, nil, nil, true
		}
		if extraChanged[key] {
			if prev.affectsGlobal || fileAffectsGlobalOrAugments(sf) {
				return nil, nil, nil, true
			}
			changed[key] = true
			continue
		}
		if sf == prev.file {
			continue
		}
		text := sf.Text()
		if text == prev.text {
			prev.file = sf
			g.allFiles[key] = prev
			continue
		}
		if prev.affectsGlobal || fileAffectsGlobalOrAugments(sf) {
			return nil, nil, nil, true
		}
		changed[key] = true
	}
	affected = map[string]bool{}
	if len(changed) == 0 {
		for _, sf := range targetFiles {
			if sf == nil {
				continue
			}
			key := sourceFilePathKey(prog, sf)
			if needsRun(key) {
				affected[key] = true
			}
		}
		return affected, changed, nil, false
	}
	freshRefs = make(map[string][]string, len(changed))
	dependents := map[string][]string{}
	for key, sf := range currentFiles {
		var refs []string
		if changed[key] {
			refs = referencedPathKeys(prog, sf)
			freshRefs[key] = refs
		} else {
			refs = g.allFiles[key].refs
		}
		for _, target := range refs {
			dependents[target] = append(dependents[target], key)
		}
	}
	visitCachedDeps(func(fileKey string, deps map[string]struct{}) {
		for dep := range deps {
			dependents[dep] = append(dependents[dep], fileKey)
		}
	})
	queue := make([]string, 0, len(changed))
	for key := range changed {
		affected[key] = true
		queue = append(queue, key)
	}
	for len(queue) > 0 {
		curr := queue[0]
		queue = queue[1:]
		for _, dep := range dependents[curr] {
			if !affected[dep] {
				affected[dep] = true
				queue = append(queue, dep)
			}
		}
	}
	for _, sf := range targetFiles {
		if sf == nil {
			continue
		}
		key := sourceFilePathKey(prog, sf)
		if !affected[key] && needsRun(key) {
			affected[key] = true
		}
	}
	return affected, changed, freshRefs, false
}

// updateSnapshots updates the stored file snapshots for the current generation.
func (g *incrementalFileGraph) updateSnapshots(
	prog *driver.Program,
	currentFiles map[string]*shimast.SourceFile,
	changed map[string]bool,
	freshRefs map[string][]string,
	fullPass bool,
) {
	if fullPass {
		g.allFiles = make(map[string]programFileSnapshot, len(currentFiles))
		for key, sf := range currentFiles {
			g.allFiles[key] = programFileSnapshot{
				file:          sf,
				text:          sf.Text(),
				refs:          referencedPathKeys(prog, sf),
				affectsGlobal: fileAffectsGlobalOrAugments(sf),
			}
		}
		return
	}
	for key := range changed {
		sf := currentFiles[key]
		g.allFiles[key] = programFileSnapshot{
			file:          sf,
			text:          sf.Text(),
			refs:          freshRefs[key],
			affectsGlobal: fileAffectsGlobalOrAugments(sf),
		}
	}
}

// fileAnalysisRecord holds one emitted file's cached analysis transform
// diagnostics and metadata dependencies from its last transform execution.
type fileAnalysisRecord struct {
	typiaDiags []Diagnostic
	coreDiags  []Diagnostic
	deps       map[string]struct{}
	unbounded  bool
}

// analysisCache retains per-file analysis transform diagnostics and dependency
// graphs across resident check-serve generations so a single-file edit only
// re-transforms the files it can affect instead of the entire Program.
//
// Soundness rules:
//   - Any added or removed Program source file triggers a full pass.
//   - Any changed file that affects global scope (ambient scripts, `.d.ts`
//     globals, `declare global`) or declares a module augmentation
//     (`declare module "..."`) — in either the previous or current generation —
//     triggers a full pass.
//   - Otherwise, affected files are the reverse transitive closure of changed
//     files across both the compiler's `GetReferencedFilePaths` graph and
//     typia's `MetadataDependency_listen` records, plus any file whose previous
//     transform reported an unbounded dependency.
//   - Diagnostics are reassembled in the exact `SourceFilesToEmit` order with
//     global `@nestia/core` diagnostics (strict mode / invalid options) placed
//     immediately after the first emitted file's typia diagnostics, matching
//     cold `check` byte-for-byte.
type analysisCache struct {
	graph       incrementalFileGraph
	globalDiags []Diagnostic
	files       map[string]*fileAnalysisRecord
}

func newAnalysisCache() *analysisCache {
	return &analysisCache{
		graph: newIncrementalFileGraph(),
		files: map[string]*fileAnalysisRecord{},
	}
}

// fileAffectsGlobalOrAugments reports whether editing file can affect types in
// files that do not directly or transitively reference it.
func fileAffectsGlobalOrAugments(file *shimast.SourceFile) bool {
	if file == nil {
		return true
	}
	if shimcompiler.FileAffectsGlobalScope(file) {
		return true
	}
	return fileHasModuleAugmentation(file)
}

// fileHasModuleAugmentation reports whether file declares a top-level string-
// named module declaration (`declare module "..."`), which can merge members
// into another module's types without that module importing this file.
func fileHasModuleAugmentation(file *shimast.SourceFile) bool {
	if file == nil {
		return false
	}
	if len(file.ModuleAugmentations) > 0 {
		return true
	}
	if file.Statements == nil {
		return false
	}
	for _, stmt := range file.Statements.Nodes {
		if stmt == nil || stmt.Kind != shimast.KindModuleDeclaration {
			continue
		}
		if mod := stmt.AsModuleDeclaration(); mod != nil && mod.Name() != nil && mod.Name().Kind == shimast.KindStringLiteral {
			return true
		}
	}
	return false
}

// programPathKey maps a native or compiler file path to the Program's canonical
// tspath.Path key without dispatching linked hooks.
func programPathKey(prog *driver.Program, fileName string) string {
	if prog == nil || prog.TSProgram == nil || fileName == "" || strings.Contains(fileName, "://") {
		return ""
	}
	return string(shimcompiler.ProgramPathKey(
		prog.TSProgram,
		shimtspath.ToRootedFilePath(fileName, prog.TSProgram.GetCurrentDirectory()),
	))
}

func sourceFilePathKey(prog *driver.Program, sf *shimast.SourceFile) string {
	if sf == nil {
		return ""
	}
	return programPathKey(prog, string(sf.FileName()))
}

func referencedPathKeys(prog *driver.Program, sf *shimast.SourceFile) []string {
	raw := shimcompiler.GetReferencedFilePaths(prog.TSProgram, sf)
	if len(raw) == 0 {
		return nil
	}
	out := make([]string, len(raw))
	for i, p := range raw {
		out[i] = string(p)
	}
	return out
}

func nonBundledSourceFiles(prog *driver.Program) map[string]*shimast.SourceFile {
	out := map[string]*shimast.SourceFile{}
	if prog == nil || prog.TSProgram == nil {
		return out
	}
	for _, sf := range prog.TSProgram.SourceFiles() {
		if sf == nil || strings.HasPrefix(string(sf.FileName()), "bundled:///") {
			continue
		}
		out[sourceFilePathKey(prog, sf)] = sf
	}
	return out
}

// run executes typia and @nestia/core analysis transforms only for affected
// files, updates the cache, and returns the complete diagnostic list in cold-
// check order along with the count of files actually transformed.
func (c *analysisCache) run(
	prog *driver.Program,
	plan plugin.Plan,
	emitFiles []*shimast.SourceFile,
) ([]Diagnostic, int) {
	currentFiles := nonBundledSourceFiles(prog)
	affected, changed, freshRefs, fullPass := c.graph.selectAffected(
		prog,
		currentFiles,
		emitFiles,
		nil,
		func(visit func(string, map[string]struct{})) {
			for key, rec := range c.files {
				visit(key, rec.deps)
			}
		},
		func(key string) bool {
			rec := c.files[key]
			return rec == nil || rec.unbounded
		},
	)
	c.graph.updateSnapshots(prog, currentFiles, changed, freshRefs, fullPass)
	if fullPass {
		c.files = make(map[string]*fileAnalysisRecord, len(emitFiles))
		c.globalDiags = nil
	}

	transformed := 0
	if fullPass || len(affected) > 0 {
		var currentKey string
		var curTypiaDiags []Diagnostic
		var curCoreDiags []Diagnostic
		var freshGlobalDiags []Diagnostic
		var curDeps map[string]struct{}
		var curUnbounded bool
		ranNonDecl := false

		recordDep := func(fileName string) {
			if currentKey == "" || fileName == "" || strings.Contains(fileName, "://") {
				return
			}
			depKey := programPathKey(prog, fileName)
			if depKey == "" || depKey == currentKey {
				return
			}
			curDeps[depKey] = struct{}{}
		}
		schemametadata.MetadataDependency_listen(prog.Checker, schemametadata.MetadataDependency_IListener{
			File:   recordDep,
			Callee: recordDep,
			Unbounded: func() {
				if currentKey != "" {
					curUnbounded = true
				}
			},
		})
		defer schemametadata.MetadataDependency_release(prog.Checker)

		typiaTransform := nestiaTypiaNodeTransform(prog, readTypiaPluginOptions(plan), func(diag Diagnostic) {
			curTypiaDiags = append(curTypiaDiags, diag)
		})
		coreTransform := nestiaCoreNodeTransform(prog, plan, func(diag Diagnostic) {
			if diag.File == "" {
				freshGlobalDiags = append(freshGlobalDiags, diag)
				return
			}
			curCoreDiags = append(curCoreDiags, diag)
		})

		for _, sf := range emitFiles {
			if sf == nil {
				continue
			}
			key := sourceFilePathKey(prog, sf)
			if !fullPass && !affected[key] {
				continue
			}
			transformed++
			if !sf.IsDeclarationFile {
				ranNonDecl = true
			}
			currentKey = key
			curTypiaDiags = nil
			curCoreDiags = nil
			curDeps = map[string]struct{}{}
			curUnbounded = false

			ec := shimprinter.NewEmitContext()
			out := sf
			if next := typiaTransform(ec, out); next != nil {
				out = next
			}
			if next := coreTransform(ec, out); next != nil {
				out = next
			}
			currentKey = ""

			c.files[key] = &fileAnalysisRecord{
				typiaDiags: curTypiaDiags,
				coreDiags:  curCoreDiags,
				deps:       curDeps,
				unbounded:  curUnbounded,
			}
		}
		if fullPass || ranNonDecl {
			c.globalDiags = freshGlobalDiags
		}
	}
	c.graph.initialized = true

	var diags []Diagnostic
	emittedGlobal := false
	for _, sf := range emitFiles {
		if sf == nil {
			continue
		}
		rec := c.files[sourceFilePathKey(prog, sf)]
		if rec != nil {
			diags = append(diags, rec.typiaDiags...)
		}
		if !emittedGlobal && !sf.IsDeclarationFile {
			diags = append(diags, c.globalDiags...)
			emittedGlobal = true
		}
		if rec != nil {
			diags = append(diags, rec.coreDiags...)
		}
	}
	return diags, transformed
}
