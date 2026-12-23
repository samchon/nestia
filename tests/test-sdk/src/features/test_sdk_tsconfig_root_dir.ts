import assert from "node:assert/strict";
import fs from "node:fs/promises";
import os from "node:os";
import path from "node:path";

import { TsConfigReader } from "../../../../packages/sdk/lib/utils/TsConfigReader";

/**
 * Verifies a tsconfig's `rootDir` is read against the file that wrote it.
 *
 * The SDK forwards the value to a temporary project in another directory, where
 * a relative spelling, or one inherited from a shared base, would name a
 * different directory.
 *
 * 1. Write a shared base and a project that extends it.
 * 2. Read the project's own, inherited, `${configDir}` and absent `rootDir`.
 * 3. Compare each with the absolute directory the compiler would use.
 *
 * @evidence contracts/testing.md#behavioral-verification The built TsConfigReader.read must return an absolute `rootDir`. Keeping the written text, or resolving an inherited value against the extending project, fails the comparison.
 * @evidence contracts/testing.md#independent-expectations TypeScript resolves a relative path option against the configuration file that declares it and `${configDir}` against the project's own directory; the expected directories are authored from that rule.
 * @evidence contracts/testing.md#distinguishing-cases The same `..` is written once in the project and once in the base, which lie at different depths. `${configDir}` in the base selects the project instead, and a project without the option must stay without it.
 * @evidence contracts/testing.md#execution-ownership The SDK unit entry discovers this function and calls the caller-built reader on one unique temporary directory, removed in finally. It starts no compiler or host.
 */
export const test_sdk_tsconfig_root_dir = async (): Promise<void> => {
  const directory: string = await fs.mkdtemp(
    path.join(os.tmpdir(), "nestia-sdk-root-dir-"),
  );
  const project: string = path.join(directory, "packages", "api");
  const base: string = path.join(directory, "config", "tsconfig.json");
  const file: string = path.join(project, "tsconfig.json");
  const read = async (
    inherited: object,
    own: object,
  ): Promise<string | undefined> => {
    await fs.writeFile(base, JSON.stringify({ compilerOptions: inherited }));
    await fs.writeFile(
      file,
      JSON.stringify({
        extends: "../../config/tsconfig.json",
        compilerOptions: own,
      }),
    );
    return (await TsConfigReader.read(file)).compilerOptions?.rootDir;
  };
  try {
    await fs.mkdir(path.dirname(base), { recursive: true });
    await fs.mkdir(project, { recursive: true });
    assert.equal(
      await read({}, { rootDir: "../" }),
      path.join(directory, "packages"),
    );
    assert.equal(await read({ rootDir: ".." }, {}), directory);
    assert.equal(
      await read({ rootDir: "${configDir}/.." }, {}),
      path.join(directory, "packages"),
    );
    assert.equal(await read({}, {}), undefined);
  } finally {
    await fs.rm(directory, { recursive: true, force: true });
  }
};
