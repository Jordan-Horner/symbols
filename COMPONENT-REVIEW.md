# v1.0.4 release review

This pass follows the path from a source file to a result in an agent on a second computer. The release gate is a native package test on Windows x64, Linux x64 and both Mac architectures.

| Component | Input and consumer | Review outcome |
|---|---|---|
| Extraction and dependency resolution | Source files and project config become symbols and file edges for the CLI and MCP tools. | The [first native run](https://github.com/Jordan-Horner/symbols/actions/runs/46277019972) exposed two Windows failures resolving TypeScript directory indexes. The resolver now uses native separators. Existing resolver tests cover relative and aliased imports. |
| Flows and communities | Symbols and import edges become inferred call paths and related groups. | Added reproducible ordering, stable lookup IDs for groups that share a label, and coverage for single-line functions and non-ASCII directories. Short names, dynamic dispatch and textual matches still limit precision. |
| Working-tree changes and rename | Git paths and textual matches become impact reports or file edits. | Git emits NUL-delimited paths. Rename preserves CRLF and literal replacement text, previews long lines, checks each changed file before replacement and reports partial application. Test fixtures cover spaces, Unicode and dollar signs. |
| Agent setup | An executable and one embedded workflow become a personal skill and MCP initialization instructions. | The package smoke test installs twice for each client in a temporary home, checks the installed executable, and exercises the CLI and MCP. The 15 MCP tool names and input schemas were compared against the working Mac binary. |
| Packaging and release | Native builds become installable archives, checksums and a registry manifest. | The protected branch requires the aggregate test check. Each platform extracts its archive and runs the contained executable. Windows runs the installed executable with only the system directory on PATH. Tagged releases use the same workflow and compute hashes from its output. |

The release evidence is attached to [PR 28](https://github.com/Jordan-Horner/symbols/pull/28). Reopen the platform pass when adding another OS or architecture, updating the C toolchain or changing archive layout. Repeat the agent pass when tool schemas or skill discovery paths change.

## Agent installer follow-up

The published v1.0.4 executable erased an added workflow rule when rerunning `syms install codex`. The installer recognized its original front matter and replaced the entire file. The updated installer preserves differing instructions in an existing generated skill while continuing to install the executable. A fresh installation still writes the bundled skill. The package smoke test exercises fresh installation, repeat installation and preservation of a custom rule for both clients. Reopen this pass if the installer adds a way to merge newer bundled instructions into customized skills.
