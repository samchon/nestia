import path from "path";

/**
 * Decides the root directory of the temporary projects the SDK compiles.
 *
 * The compiler emits each file at its path relative to `rootDir`, so the
 * directory given to the compiler and the one used to find the emitted files
 * must be the same.
 *
 * @evidence contracts/common.md#principled-implementation TypeScript requires `rootDir` to contain every source file, so the root is the closest directory that contains both the project directory and the configured `rootDir`.
 * @evidence contracts/common.md#clear-and-simple-design One function shared by the configuration loader and the controller compiler, with a private containment check.
 * @evidence contracts/common.md#prohibited-implementation-shortcuts The rule depends on the two directories only, not on a project layout.
 * @evidence contracts/common.md#meaningful-documentation The comment states why the directory matters to both the compiler and the reader of its output.
 * @evidence contracts/portability.md#os-neutral-implementation Containment is decided by `path.relative`, which returns an absolute path between Windows drives, so directories that share no ancestor are recognized without parsing drive letters. Symbolic links are not resolved.
 */
export namespace SourceRoot {
  /**
   * Returns the closest directory that contains both `base` and the project's
   * `rootDir`.
   *
   * A `rootDir` inside `base`, such as `src`, does not narrow the result,
   * because `nestia.config.ts` usually lives beside that directory. Without a
   * `rootDir`, or when the two share no ancestor, `base` is returned.
   *
   * @evidence contracts/common.md#principled-implementation Walking up from `base` finds the first ancestor that contains `rootDir`, and every ancestor of `base` contains `base`, so the result contains both and no deeper directory does.
   * @evidence contracts/common.md#clear-and-simple-design One upward loop.
   * @evidence contracts/common.md#prohibited-implementation-shortcuts Falling back to `base` is the meaning of an absent `rootDir`, and for an unreachable one the compiler reports TS6059 only for files outside `base`.
   * @evidence contracts/common.md#meaningful-documentation The comment states the result for an inner, an absent and an unreachable `rootDir`.
   * @evidence contracts/portability.md#os-neutral-implementation Both arguments are absolute native paths, and the loop ends at the filesystem root, where `path.dirname` returns its argument.
   */
  export const resolve = (base: string, rootDir: unknown): string => {
    if (typeof rootDir !== "string") return base;
    let current: string = base;
    while (contains(current, rootDir) === false) {
      const parent: string = path.dirname(current);
      if (parent === current) return base;
      current = parent;
    }
    return current;
  };

  const contains = (directory: string, target: string): boolean => {
    const relative: string = path.relative(directory, target);
    return (
      relative !== ".." &&
      relative.startsWith(`..${path.sep}`) === false &&
      path.isAbsolute(relative) === false
    );
  };
}
