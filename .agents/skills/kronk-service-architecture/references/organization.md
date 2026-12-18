# Organizing Go source and tests

Choose a typical change and identify what the reader must understand to make it safely. Split a file when you can name a responsibility the reader can then skip. Count comments and blank lines toward the size guidance in `SKILL.md`. Size alone never requires a split.

- Start with the existing file that owns the behavior. If the new behavior changes independently, use a sibling file in the same package before introducing a package, interface or exported name.
- Use a predictable feature prefix, such as `response_input.go` and `response_stream.go`. Keep public entry points and orchestration easy to find. Put types beside their methods, validation and private helpers rather than collecting unrelated declarations in `helpers.go` or `types.go`.
- Keep operations together when correctness depends on their order or shared state. For example, separate Responses input normalization from streaming, but keep the reasoning, text and tool event transitions together. Pair native resource creation with cleanup, including failure paths.
- Group tests by the behavior they protect. Mirror the implementation name when practical, such as `params_parse_test.go` for request parameter parsing. Keep shared fixtures in one place and cross-cutting tests with the workflow they exercise.
- For a focused fix, leave unrelated reorganization for another change. For a split, move declarations with their comments, preserve initialization order and build constraints, and check references to old paths in tooling and docs. Keep behavior changes separate. Never trim documentation to hit a line target.
