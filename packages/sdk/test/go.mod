module github.com/samchon/nestia/packages/sdk/test

go 1.27

require (
	github.com/microsoft/typescript-go/shim/ast v0.0.0
	github.com/microsoft/typescript-go/shim/printer v0.0.0
	github.com/samchon/nestia/packages/core/native v0.0.0
	github.com/samchon/nestia/packages/sdk/native v0.0.0
	github.com/samchon/ttsc/packages/ttsc v0.0.0
	github.com/samchon/typia/packages/typia/native v0.0.0-20261219225533-021b8a7e3a17
)

require (
	github.com/Microsoft/go-winio v0.6.4 // indirect
	github.com/klauspost/compress v1.20.5 // indirect
	github.com/klauspost/cpuid/v2 v2.2.10 // indirect
	github.com/microsoft/TypeScript/tsc v0.0.0-20261217180605-715a8bf8d11b // indirect
	github.com/microsoft/TypeScript/tsc/shim/ast v0.0.0 // indirect
	github.com/microsoft/TypeScript/tsc/shim/bundled v0.0.0 // indirect
	github.com/microsoft/TypeScript/tsc/shim/checker v0.0.0 // indirect
	github.com/microsoft/TypeScript/tsc/shim/compiler v0.0.0 // indirect
	github.com/microsoft/TypeScript/tsc/shim/core v0.0.0 // indirect
	github.com/microsoft/TypeScript/tsc/shim/diagnosticwriter v0.0.0 // indirect
	github.com/microsoft/TypeScript/tsc/shim/parser v0.0.0 // indirect
	github.com/microsoft/TypeScript/tsc/shim/printer v0.0.0 // indirect
	github.com/microsoft/TypeScript/tsc/shim/scanner v0.0.0 // indirect
	github.com/microsoft/TypeScript/tsc/shim/transformers v0.0.0 // indirect
	github.com/microsoft/TypeScript/tsc/shim/tsoptions v0.0.0 // indirect
	github.com/microsoft/TypeScript/tsc/shim/tspath v0.0.0 // indirect
	github.com/microsoft/TypeScript/tsc/shim/vfs v0.0.0 // indirect
	github.com/microsoft/TypeScript/tsc/shim/vfs/cachedvfs v0.0.0 // indirect
	github.com/microsoft/TypeScript/tsc/shim/vfs/osvfs v0.0.0 // indirect
	github.com/microsoft/typescript-go/shim/bundled v0.0.0 // indirect
	github.com/microsoft/typescript-go/shim/checker v0.0.0 // indirect
	github.com/microsoft/typescript-go/shim/compiler v0.0.0 // indirect
	github.com/microsoft/typescript-go/shim/core v0.0.0 // indirect
	github.com/microsoft/typescript-go/shim/diagnosticwriter v0.0.0 // indirect
	github.com/microsoft/typescript-go/shim/parser v0.0.0 // indirect
	github.com/microsoft/typescript-go/shim/scanner v0.0.0 // indirect
	github.com/microsoft/typescript-go/shim/tsoptions v0.0.0 // indirect
	github.com/microsoft/typescript-go/shim/tspath v0.0.0 // indirect
	github.com/microsoft/typescript-go/shim/vfs v0.0.0 // indirect
	github.com/microsoft/typescript-go/shim/vfs/cachedvfs v0.0.0 // indirect
	github.com/microsoft/typescript-go/shim/vfs/osvfs v0.0.0 // indirect
	github.com/zeebo/xxh3 v1.1.0 // indirect
	golang.org/x/sync v0.25.0 // indirect
	golang.org/x/sys v0.50.0 // indirect
	golang.org/x/text v0.44.0 // indirect
)

replace (
	github.com/microsoft/TypeScript/tsc/shim/ast => github.com/samchon/ttsc/packages/ttsc/bridge/ast v0.0.0-20261220005851-afd7c058eaf8
	github.com/microsoft/TypeScript/tsc/shim/astnav => github.com/samchon/ttsc/packages/ttsc/bridge/astnav v0.0.0-20261220005851-afd7c058eaf8
	github.com/microsoft/TypeScript/tsc/shim/bundled => github.com/samchon/ttsc/packages/ttsc/bridge/bundled v0.0.0-20261220005851-afd7c058eaf8
	github.com/microsoft/TypeScript/tsc/shim/checker => github.com/samchon/ttsc/packages/ttsc/bridge/checker v0.0.0-20261220005851-afd7c058eaf8
	github.com/microsoft/TypeScript/tsc/shim/compiler => github.com/samchon/ttsc/packages/ttsc/bridge/compiler v0.0.0-20261220005851-afd7c058eaf8
	github.com/microsoft/TypeScript/tsc/shim/core => github.com/samchon/ttsc/packages/ttsc/bridge/core v0.0.0-20261220005851-afd7c058eaf8
	github.com/microsoft/TypeScript/tsc/shim/diagnosticwriter => github.com/samchon/ttsc/packages/ttsc/bridge/diagnosticwriter v0.0.0-20261220005851-afd7c058eaf8
	github.com/microsoft/TypeScript/tsc/shim/lsp => github.com/samchon/ttsc/packages/ttsc/bridge/lsp v0.0.0-20261220005851-afd7c058eaf8
	github.com/microsoft/TypeScript/tsc/shim/parser => github.com/samchon/ttsc/packages/ttsc/bridge/parser v0.0.0-20261220005851-afd7c058eaf8
	github.com/microsoft/TypeScript/tsc/shim/printer => github.com/samchon/ttsc/packages/ttsc/bridge/printer v0.0.0-20261220005851-afd7c058eaf8
	github.com/microsoft/TypeScript/tsc/shim/scanner => github.com/samchon/ttsc/packages/ttsc/bridge/scanner v0.0.0-20261220005851-afd7c058eaf8
	github.com/microsoft/TypeScript/tsc/shim/stringutil => github.com/samchon/ttsc/packages/ttsc/bridge/stringutil v0.0.0-20261220005851-afd7c058eaf8
	github.com/microsoft/TypeScript/tsc/shim/transformers => github.com/samchon/ttsc/packages/ttsc/bridge/transformers v0.0.0-20261220005851-afd7c058eaf8
	github.com/microsoft/TypeScript/tsc/shim/tsoptions => github.com/samchon/ttsc/packages/ttsc/bridge/tsoptions v0.0.0-20261220005851-afd7c058eaf8
	github.com/microsoft/TypeScript/tsc/shim/tspath => github.com/samchon/ttsc/packages/ttsc/bridge/tspath v0.0.0-20261220005851-afd7c058eaf8
	github.com/microsoft/TypeScript/tsc/shim/vfs => github.com/samchon/ttsc/packages/ttsc/bridge/vfs v0.0.0-20261220005851-afd7c058eaf8
	github.com/microsoft/TypeScript/tsc/shim/vfs/cachedvfs => github.com/samchon/ttsc/packages/ttsc/bridge/vfs/cachedvfs v0.0.0-20261220005851-afd7c058eaf8
	github.com/microsoft/TypeScript/tsc/shim/vfs/osvfs => github.com/samchon/ttsc/packages/ttsc/bridge/vfs/osvfs v0.0.0-20261220005851-afd7c058eaf8
	// The facades under ttsc/shim keep the shim module paths nestia imports and
	// alias the bridges under ttsc/bridge, which reach TypeScript 7.1.
	github.com/microsoft/typescript-go/shim/ast => github.com/samchon/ttsc/packages/ttsc/shim/ast v0.0.0-20261220005851-afd7c058eaf8
	github.com/microsoft/typescript-go/shim/astnav => github.com/samchon/ttsc/packages/ttsc/shim/astnav v0.0.0-20261220005851-afd7c058eaf8
	github.com/microsoft/typescript-go/shim/bundled => github.com/samchon/ttsc/packages/ttsc/shim/bundled v0.0.0-20261220005851-afd7c058eaf8
	github.com/microsoft/typescript-go/shim/checker => github.com/samchon/ttsc/packages/ttsc/shim/checker v0.0.0-20261220005851-afd7c058eaf8
	github.com/microsoft/typescript-go/shim/compiler => github.com/samchon/ttsc/packages/ttsc/shim/compiler v0.0.0-20261220005851-afd7c058eaf8
	github.com/microsoft/typescript-go/shim/core => github.com/samchon/ttsc/packages/ttsc/shim/core v0.0.0-20261220005851-afd7c058eaf8
	github.com/microsoft/typescript-go/shim/diagnosticwriter => github.com/samchon/ttsc/packages/ttsc/shim/diagnosticwriter v0.0.0-20261220005851-afd7c058eaf8
	github.com/microsoft/typescript-go/shim/lsp => github.com/samchon/ttsc/packages/ttsc/shim/lsp v0.0.0-20261220005851-afd7c058eaf8
	github.com/microsoft/typescript-go/shim/parser => github.com/samchon/ttsc/packages/ttsc/shim/parser v0.0.0-20261220005851-afd7c058eaf8
	github.com/microsoft/typescript-go/shim/printer => github.com/samchon/ttsc/packages/ttsc/shim/printer v0.0.0-20261220005851-afd7c058eaf8
	github.com/microsoft/typescript-go/shim/scanner => github.com/samchon/ttsc/packages/ttsc/shim/scanner v0.0.0-20261220005851-afd7c058eaf8
	github.com/microsoft/typescript-go/shim/stringutil => github.com/samchon/ttsc/packages/ttsc/shim/stringutil v0.0.0-20261220005851-afd7c058eaf8
	github.com/microsoft/typescript-go/shim/transformers => github.com/samchon/ttsc/packages/ttsc/shim/transformers v0.0.0-20261220005851-afd7c058eaf8
	github.com/microsoft/typescript-go/shim/tsoptions => github.com/samchon/ttsc/packages/ttsc/shim/tsoptions v0.0.0-20261220005851-afd7c058eaf8
	github.com/microsoft/typescript-go/shim/tspath => github.com/samchon/ttsc/packages/ttsc/shim/tspath v0.0.0-20261220005851-afd7c058eaf8
	github.com/microsoft/typescript-go/shim/vfs => github.com/samchon/ttsc/packages/ttsc/shim/vfs v0.0.0-20261220005851-afd7c058eaf8
	github.com/microsoft/typescript-go/shim/vfs/cachedvfs => github.com/samchon/ttsc/packages/ttsc/shim/vfs/cachedvfs v0.0.0-20261220005851-afd7c058eaf8
	github.com/microsoft/typescript-go/shim/vfs/osvfs => github.com/samchon/ttsc/packages/ttsc/shim/vfs/osvfs v0.0.0-20261220005851-afd7c058eaf8
	github.com/samchon/nestia/packages/core/native => ../../core/native
	github.com/samchon/nestia/packages/sdk/native => ../native
	github.com/samchon/ttsc/packages/ttsc => github.com/samchon/ttsc/packages/ttsc v0.0.0-20261220005851-afd7c058eaf8
)
