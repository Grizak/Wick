# Changelog

## [Unreleased]

## [v5.3.0] - 2026-12-23

- Add payload-carrying sum types, variant construction, exhaustive matches, and LLVM lowering
- Fix compiler segfault on undeclared variables inside function bodies
- Semantic analyzer type-checks non-generic function bodies, but skips generic function bodies and standalone call statements; undeclared variables in unused generic bodies are not reported by this pass

## [v5.2.2] - 2026-12-22

- Fix issue with parser ending up in an infinite loop

## [v5.2.1] - 2026-12-22

- Fix deadlock issue with toolchain extraction lock

## [v5.2.0] - 2026-12-21

- Added generic types on functions

## [v5.1.7] - 2026-12-15

- Update the linguist config to make github not see a bunch of header files I didn't write

## [v5.1.6] - 2026-12-14

- Updates to the internal toolchain that is used to make builds faster

## [v5.1.5] - 2026-12-8

- Bugfix for nil pointer dereference in types.go

## [v5.1.4] - 2026-12-7

- Bugfix for panic

## [v5.1.3] - 2026-12-7

- Update release workflow to let github generate release notes

## [v5.1.2] - 2026-12-7

- Forgot to update changelog

## [v5.1.1] - 2026-12-7

- Added lsp server to wick

## [v5.0.2] - 2026-11-30

- Update workflow to fetch all required files from lfs

## [v5.0.1] - 2026-11-30

- Updated build workflow to fetch submodules

## [v5.0.0] - 2026-11-30

- Added v command as an alias for version
- Added the runtime
- Made the main function mandatory (**breaking change**)
- Added the stdlib
- Made namespaced bare function calls actually work

## [v4.5.4] - 2026-11-20

- Updated packages script (again)

## [v4.5.3] - 2026-11-20

- Updated packages script

## [v4.5.2] - 2026-11-20

- Updated linux repo's script to actally function

## [v4.5.1] - 2026-11-20

- Reran fetch tools to make the macos build work

## [v4.5.0] - 2026-11-20

- Added bare function call support
- Added FFI

## [v4.4.1] - 2026-11-12

- Bugfixes for linker flags to make cross-linking work

## [v4.4.0] - 2026-11-11

- Added **--ldflags**
- Added in-house linking and a dedicated link command

## [v4.3.1] - 2026-11-09

- Do lto for wick binary itself
- General bugfixes

## [v4.3.0] - 2026-11-03

- Implemented modules

## [v4.2.8] - 2026-11-03

- Fix issue with opt passes that caused a segfault

## [v4.2.7] - 2026-11-03

- Fix workflow (AGAIN)

## [v4.2.6] - 2026-11-03

- Fix workflow (again)

## [v4.2.5] - 2026-11-03

- Fix workflow (again)

## [v4.2.4] - 2026-11-02

- Fix workflow

## [v4.2.3] - 2026-11-02

- Made some fixes to the release workflow

## [v4.2.2] - 2026-11-02

- Made linux builds completely static

## [v4.2.1] - 2026-10-27

- Bugfix: llvm.RegisterAllTargetInfos() added
- Implemented opt passes

## [v4.2.0] - 2026-10-27

- Added an actual markdown parser to add color and formatting to the changelogs

## [v4.1.4] - 2026-10-27

- Update the versioning to be more robust

## [v4.1.3] - 2026-10-27

- Update workflow to use a go script to copy assets

## [v4.1.2] - 2026-10-27

- Update workflow to commit assets dir

## [v4.1.1] - 2026-10-27

- Updated the workflow to run the before hooks there instead of in goreleaser

## [v4.1.0] - 2026-10-27

- Added changelog command
- Made it read the changelog from inside the binary

## [v4.0.2] - 2026-10-26

Added changelog for this version and v4.0.1 because I forgot for that version and the release then subsequently failed

## [v4.0.1] - 2026-10-26

Removed "go mod tidy" from build ci because it broke goreleaser's git check

## [v4.0.0] - 2026-10-26

### Added

- New build backend with tinygo/llvm

### Not A Breaking Release!

- Old code will still continue functioning
- Old flags are still supported
- 4.0.0 just makes me feel good
