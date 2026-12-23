import assert from "node:assert/strict";
import path from "node:path";

import { SourceRoot } from "../../../../packages/sdk/lib/utils/SourceRoot";

/**
 * Verifies the temporary project root covers both the working directory and the
 * configured `rootDir`.
 *
 * A `rootDir` above the project must be respected, or files of a sibling
 * package fail with TS6059. A `rootDir` below it must not narrow the root,
 * because `nestia.config.ts` usually lives beside `src`.
 *
 * 1. Resolve parent, grandparent and sibling directories from a nested project.
 * 2. Resolve absent, null, equal and inner directories, which keep the project.
 * 3. Resolve an inner directory whose name starts with two dots.
 *
 * @evidence contracts/testing.md#behavioral-verification The built SourceRoot.resolve must return an ancestor for a `rootDir` outside the project and the project itself otherwise. Always returning the project fails the first group, and returning `rootDir` unchanged fails the sibling and inner cases.
 * @evidence contracts/testing.md#independent-expectations Each expected directory is an authored literal that follows from the TypeScript rule that `rootDir` contains every source file.
 * @evidence contracts/testing.md#distinguishing-cases Outer directories widen the root while absent, null, equal and inner ones do not. A sibling separates the shared ancestor from `rootDir` itself, and `..shared` separates a directory name from a parent segment.
 * @evidence contracts/testing.md#execution-ownership The SDK unit entry discovers this function and calls the caller-built operation on lexical paths, without creating files or starting a compiler.
 */
export const test_sdk_source_root = (): void => {
  const workspace: string = path.resolve("workspace");
  const project: string = path.join(workspace, "packages", "api");
  const cases: Array<[unknown, string]> = [
    [path.join(workspace, "packages"), path.join(workspace, "packages")],
    [workspace, workspace],
    [
      path.join(workspace, "packages", "common"),
      path.join(workspace, "packages"),
    ],
    [undefined, project],
    [null, project],
    [project, project],
    [path.join(project, "src"), project],
    [path.join(project, "..shared"), project],
  ];
  for (const [rootDir, expected] of cases)
    assert.equal(SourceRoot.resolve(project, rootDir), expected);
};
