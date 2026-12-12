const assert = require("node:assert/strict");
const fs = require("node:fs");
const os = require("node:os");
const path = require("node:path");

const descriptor = require("../../native/transform.cjs");

/**
 * Verifies the `@nestia/core` plugin descriptor declares the resident watch,
 * resident transform, and check-source preservation capabilities supported by
 * `ttsc-nestia`.
 *
 * `ttsc` relies on descriptor capabilities rather than plugin names to admit a
 * host to `check-serve`, `transform-serve`, and source-preserving shared check
 * paths. Omitting any of these booleans silently degrades watch cycles to cold
 * spawns or blocks shared-check admission.
 *
 * 1. Create a temporary consumer directory with a matching `typia` manifest.
 * 2. Call the real `@nestia/core/native/transform.cjs` descriptor factory.
 * 3. Assert `preservesCheckSources`, `residentCheck`, `residentTransform`,
 *    `emitObservations`, `emitProvenance`, and `environmentInputs` are `true`.
 *
 * @evidence contracts/testing.md#behavioral-verification The real descriptor factory runs over an authored temporary project and its returned capabilities object is asserted directly.
 * @evidence contracts/testing.md#independent-expectations The capability field names and boolean `true` opt-ins come from ttsc's `ITtscPluginCapabilities` protocol contract rather than being read back from the descriptor.
 * @evidence contracts/testing.md#distinguishing-cases Covers the matching-version descriptor return path and asserts both the new incremental/source-preservation capabilities and the existing observation/provenance capabilities; version-mismatch rejection is owned by `test_typia_version_guard`.
 * @evidence contracts/testing.md#execution-ownership The package `test:unit` entry explicitly registers this matching exported case with Node test; it runs purely in-process over a temporary directory without compiling Go binaries or spawning `ttsc`.
 */
export function test_descriptor_capabilities(): void {
  const root = fs.mkdtempSync(
    path.join(os.tmpdir(), "nestia-core-capabilities-unit-"),
  );
  try {
    const manifest = path.join(root, "node_modules/typia/package.json");
    fs.mkdirSync(path.dirname(manifest), { recursive: true });
    fs.writeFileSync(
      manifest,
      JSON.stringify({ name: "typia", version: descriptor.typiaVersion }),
    );
    const plugin = descriptor({ projectRoot: root });
    assert.deepEqual(plugin.capabilities, {
      emitObservations: true,
      emitProvenance: true,
      environmentInputs: true,
      preservesCheckSources: true,
      residentCheck: true,
      residentTransform: true,
    });
  } finally {
    fs.rmSync(root, { recursive: true, force: true });
  }
}
