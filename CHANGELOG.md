# Changelog

## [0.16.0](https://github.com/zkrebbekx/promptr/compare/v0.15.1...v0.16.0) (2026-12-21)


### Features

* typed provider errors, strict lint and a Go 1.26 floor ([#44](https://github.com/zkrebbekx/promptr/issues/44)) ([9c6278c](https://github.com/zkrebbekx/promptr/commit/9c6278c1ca33e7dd62567b6616d037115d84f8bc))

## [0.15.1](https://github.com/zkrebbekx/promptr/compare/v0.15.0...v0.15.1) (2026-06-29)


### Bug Fixes

* **playground:** resolve union returns in schema-aligned parse ([#40](https://github.com/zkrebbekx/promptr/issues/40)) ([1da4f7b](https://github.com/zkrebbekx/promptr/commit/1da4f7b0f898fd7cd149af4d00e57ddbbf503652))

## [0.15.0](https://github.com/zkrebbekx/promptr/compare/v0.14.2...v0.15.0) (2026-06-28)


### Features

* **codegen:** schema-aligned playground parse + TargetType reflect builder ([#36](https://github.com/zkrebbekx/promptr/issues/36)) ([c486143](https://github.com/zkrebbekx/promptr/commit/c4861435b035acf00becbe7c1e25619e4f7b0b33))

## [0.14.2](https://github.com/zkrebbekx/promptr/compare/v0.14.1...v0.14.2) (2026-06-28)


### Bug Fixes

* propagate orchestrator options to sub-agents; harden parser block-comment ([#34](https://github.com/zkrebbekx/promptr/issues/34)) ([5d5c5dd](https://github.com/zkrebbekx/promptr/commit/5d5c5ddf9f5cf98f21235ae9aac4eb64598dd683))

## [0.14.1](https://github.com/zkrebbekx/promptr/compare/v0.14.0...v0.14.1) (2026-06-28)


### Bug Fixes

* **coerce:** bound parser recursion to prevent stack-overflow crash ([#32](https://github.com/zkrebbekx/promptr/issues/32)) ([c942d2b](https://github.com/zkrebbekx/promptr/commit/c942d2be6adce5e88016a2c13562e4c1e4810c1f))

## [0.14.0](https://github.com/zkrebbekx/promptr/compare/v0.13.0...v0.14.0) (2026-06-27)


### Features

* multi-agent orchestration — functions as auto-wired sub-agents ([#29](https://github.com/zkrebbekx/promptr/issues/29)) ([71f1f69](https://github.com/zkrebbekx/promptr/commit/71f1f69d7637065a210b37f65d12553a6025679c))

## [0.13.0](https://github.com/zkrebbekx/promptr/compare/v0.12.0...v0.13.0) (2026-06-27)


### Features

* live test runner — emit Go tests from `test` blocks with typed assertions ([#27](https://github.com/zkrebbekx/promptr/issues/27)) ([fd12ee9](https://github.com/zkrebbekx/promptr/commit/fd12ee9b8b9876a3cfd7f6aeb5b7dad9adbb3b49))

## [0.12.0](https://github.com/zkrebbekx/promptr/compare/v0.11.0...v0.12.0) (2026-06-27)


### Features

* promptr fmt — comment-preserving canonical formatter ([#23](https://github.com/zkrebbekx/promptr/issues/23)) ([c804a09](https://github.com/zkrebbekx/promptr/commit/c804a091c61fc3f50f7d91a9e4a058048ada4184))

## [0.11.0](https://github.com/zkrebbekx/promptr/compare/v0.10.0...v0.11.0) (2026-06-27)


### Features

* streaming tool calls (RunToolsStream + StreamToolProvider) ([#21](https://github.com/zkrebbekx/promptr/issues/21)) ([f898b36](https://github.com/zkrebbekx/promptr/commit/f898b368fe50df4d1c46ff254c9ca625058410b5))

## [0.10.0](https://github.com/zkrebbekx/promptr/compare/v0.9.0...v0.10.0) (2026-06-27)


### Features

* opt-in parallel tool dispatch ([#19](https://github.com/zkrebbekx/promptr/issues/19)) ([bd55ff8](https://github.com/zkrebbekx/promptr/commit/bd55ff84dec4884c7c40b3d72acdbf0578f72a2b))

## [0.9.0](https://github.com/zkrebbekx/promptr/compare/v0.8.0...v0.9.0) (2026-06-27)


### Features

* native tool-calling for gemini & ollama ([#17](https://github.com/zkrebbekx/promptr/issues/17)) ([d80f23a](https://github.com/zkrebbekx/promptr/commit/d80f23ac56ad67479219dc86240f7e610d9f0828))

## [0.8.0](https://github.com/zkrebbekx/promptr/compare/v0.7.0...v0.8.0) (2026-06-27)


### Features

* @assert/[@check](https://github.com/check) field validation via valx ([#15](https://github.com/zkrebbekx/promptr/issues/15)) ([f7b2d4d](https://github.com/zkrebbekx/promptr/commit/f7b2d4d915f463b1bee57f72ba09b17fc89451aa))

## [0.7.0](https://github.com/zkrebbekx/promptr/compare/v0.6.0...v0.7.0) (2026-06-27)


### Features

* v0.7 capability-preserving observability hooks ([#13](https://github.com/zkrebbekx/promptr/issues/13)) ([53f17cc](https://github.com/zkrebbekx/promptr/commit/53f17cc3120d495b90726bdcae92516f95a1082f))

## [0.6.0](https://github.com/zkrebbekx/promptr/compare/v0.5.0...v0.6.0) (2026-06-27)


### Features

* v0.6 tool-calling & bounded agent loop ([#11](https://github.com/zkrebbekx/promptr/issues/11)) ([35f20af](https://github.com/zkrebbekx/promptr/commit/35f20af1248e9e86821a7b464705e9be403aae6b))

## [0.5.0](https://github.com/zkrebbekx/promptr/compare/v0.4.0...v0.5.0) (2026-06-27)


### Features

* **v0.5:** observability, validation, recorded provider, editor support ([#9](https://github.com/zkrebbekx/promptr/issues/9)) ([8164522](https://github.com/zkrebbekx/promptr/commit/81645222aedc48750c62dc09b824cbe64eaa3361))

## [0.4.0](https://github.com/zkrebbekx/promptr/compare/v0.3.0...v0.4.0) (2026-06-27)


### Features

* **v0.4:** token streaming and multimodal inputs ([#7](https://github.com/zkrebbekx/promptr/issues/7)) ([661abb1](https://github.com/zkrebbekx/promptr/commit/661abb163d1fd6eb733e4606b308124ab8091f5b))

## [0.3.0](https://github.com/zkrebbekx/promptr/compare/v0.2.0...v0.3.0) (2026-06-27)


### Features

* **v0.3:** union types, maps, and field attributes ([#5](https://github.com/zkrebbekx/promptr/issues/5)) ([890ac08](https://github.com/zkrebbekx/promptr/commit/890ac08a6aad964c801796a367e995f116596f9b))

## [0.2.0](https://github.com/zkrebbekx/promptr/compare/v0.1.0...v0.2.0) (2026-06-27)


### Features

* **v0.2:** runtime template engine, multi-provider, client policies ([#2](https://github.com/zkrebbekx/promptr/issues/2)) ([ef63acd](https://github.com/zkrebbekx/promptr/commit/ef63acdef127989e98dbf0b57451059faefe0f66))

## 0.1.0 (2026-06-26)


### Features

* **codegen+runtime:** .promptr -&gt; Go compiler, CLI, runtime, fake provider ([81c5c8a](https://github.com/zkrebbekx/promptr/commit/81c5c8a33c5b39589c56739c425726c2e6bd1a8e))
* **coerce:** schema-aligned parser kernel ([f50cf8e](https://github.com/zkrebbekx/promptr/commit/f50cf8e19e74e6383156f8b164e6c5ecd437bc65))
* **dsl:** .promptr lexer, parser and AST ([f5e1553](https://github.com/zkrebbekx/promptr/commit/f5e1553fc473fb66c92fb9d321431dc2d1ceb56c))
* **playground+release:** WASM playground, CI/release pipeline, lint clean ([e1c088e](https://github.com/zkrebbekx/promptr/commit/e1c088e76bb0abf7fa4a6c7cd06d724bb499da3a))
* **providers:** net/http Anthropic Messages adapter (no SDK) ([b9bf6a0](https://github.com/zkrebbekx/promptr/commit/b9bf6a09873d32eb3e812971f286e8e9d6b5f2a3))
