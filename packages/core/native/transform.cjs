const crypto = require("node:crypto");
const fs = require("node:fs");
const path = require("node:path");

// Runtime counterpart of the typia Go release pinned in native/go.mod.
// A dependency range can deduplicate both resolutions to a later runtime.
const TYPIA_TRANSFORM_VERSION = "15.6.0";

// `@nestia/core` ttsc plugin descriptor.
//
// `source` is the Go command package of the executable transform host
// (`cmd/ttsc-nestia`, package `main`).
//
// `@nestia/sdk` is NOT a standalone ttsc plugin: its Go transform is declared
// here as a `contributor`, discovered by resolving `@nestia/sdk` from the
// project. ttsc statically links a contributor's Go source into this host
// binary. Consequences:
//
//   - A project that depends on `@nestia/core` but not `@nestia/sdk` never
//     links, compiles, or ships any SDK transform code.
//   - When the `@nestia/core` plugin itself is disabled, this descriptor is
//     never evaluated, so the SDK contributor is never linked either.
function createTtscPlugin(context) {
  const typia = assertTypiaVersion(context);
  const proven = typia.filter((manifest) => manifest.realpath !== null);
  const plugin = {
    name: "@nestia/core",
    source: path.resolve(__dirname, "cmd", "ttsc-nestia"),
    composes: ["typia/lib/transform"],
    // Every variable outside ttsc's own namespace that can change the host's
    // output is read through the program's recorded Env, so ttsc keys its
    // outputs by those reads; only a crash's stderr stack reads one directly.
    // `preservesCheckSources`: neither typia nor @nestia/core inserts a source
    // preamble before the compiler loads its Program.
    // `residentCheck`: the host answers `check-serve`, so a no-emit watch keeps
    // one Program across saves with incremental diagnostics and transforms.
    // `residentTransform`: the host answers `transform-serve`, so async
    // bundler transforms lend parsed files and reuse unaffected file outputs.
    capabilities: {
      emitObservations: true,
      emitProvenance: true,
      environmentInputs: true,
      preservesCheckSources: true,
      residentCheck: true,
      residentTransform: true,
    },
    // a typia upgrade must evaluate the version check again
    hostInputs: typia.map((manifest) => manifest.file),
    hostInputHashes: Object.fromEntries(
      proven.map((manifest) => [manifest.file, manifest.hash]),
    ),
    hostInputRealpaths: Object.fromEntries(
      proven.map((manifest) => [manifest.file, manifest.realpath]),
    ),
  };
  const sdk = resolveSdkContributorSource(context);
  if (sdk !== null) plugin.contributors = [{ name: "sdk", source: sdk }];
  return plugin;
}

// The typia transform this host runs is compiled from the typia Go source
// nestia's own `go.mod` pins, never from the typia package the project installs,
// while the code it emits calls that installed package's runtime. A project
// resolving another typia version would run mismatched code with no error until
// a call reaches the difference (#1663), so the build stops and names both
// versions. Compare both installed resolutions to the pinned transform release:
// matching each other is insufficient when a dependency range admits an upgrade.
//
// Returns the typia manifests read, with their evaluation-time proofs for ttsc.
function assertTypiaVersion(context) {
  const expected = resolveTypiaManifest([__dirname]);
  const actual =
    context && typeof context.projectRoot === "string"
      ? resolveTypiaManifest([context.projectRoot])
      : null;
  const mismatch = [expected, actual].find(
    (manifest) =>
      manifest !== null && manifest.version !== TYPIA_TRANSFORM_VERSION,
  );
  if (mismatch !== undefined)
    throw new Error(
      [
        `@nestia/core runs the typia ${TYPIA_TRANSFORM_VERSION} transform, but this installation resolves typia ${mismatch.version} (${mismatch.file}).`,
        `The generated code would call typia ${mismatch.version}'s runtime with typia ${TYPIA_TRANSFORM_VERSION}'s output.`,
        `Install typia@${TYPIA_TRANSFORM_VERSION}, or a @nestia/core release built for typia ${mismatch.version}.`,
      ].join(" "),
    );
  return [
    ...new Map(
      [expected, actual]
        .filter((manifest) => manifest !== null)
        .map((manifest) => [manifest.file, manifest]),
    ).values(),
  ];
}

function resolveTypiaManifest(paths) {
  try {
    const file = require.resolve("typia/package.json", { paths });
    const contents = fs.readFileSync(file);
    const version = JSON.parse(contents.toString("utf8")).version;
    if (typeof version !== "string") return null;
    let realpath = null;
    try {
      realpath = fs.realpathSync.native(file);
    } catch {
      // Keep the version guard, but leave an unprovable input unhashed.
    }
    return {
      file,
      version,
      hash: crypto.createHash("sha256").update(contents).digest("hex"),
      realpath,
    };
  } catch {
    return null;
  }
}

function resolveSdkContributorSource(context) {
  const paths = [__dirname];
  if (context && typeof context.projectRoot === "string")
    paths.push(context.projectRoot);
  try {
    const manifest = require.resolve("@nestia/sdk/package.json", { paths });
    const source = path.resolve(path.dirname(manifest), "native", "sdk");
    return fs.existsSync(source) ? source : null;
  } catch {
    return null;
  }
}

module.exports = createTtscPlugin;
module.exports.typiaVersion = TYPIA_TRANSFORM_VERSION;
module.exports.createTtscPlugin = createTtscPlugin;
