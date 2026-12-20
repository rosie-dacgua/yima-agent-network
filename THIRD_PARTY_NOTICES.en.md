# Third-party licenses

[简体中文](THIRD_PARTY_NOTICES.md) · **English**

See [docs/GO-LICENSE](docs/GO-LICENSE) for the Go standard library and runtime license. The files [go.mod](go.mod) and [go.sum](go.sum) record module versions and integrity checks. This repository does not bundle third-party source code. When distributing binaries, include the applicable LICENSE, NOTICE, and additional notices from the corresponding module versions.

| Modules | License |
| --- | --- |
| github.com/modelcontextprotocol/go-sdk | Apache-2.0, with some earlier contributions under MIT and documentation under CC-BY-4.0 |
| github.com/google/uuid, github.com/remyoudompheng/bigfft, github.com/yosida95/uritemplate/v3 | BSD-3-Clause |
| github.com/google/jsonschema-go, github.com/dustin/go-humanize, github.com/mattn/go-isatty, github.com/ncruces/go-strftime, github.com/segmentio/asm, github.com/segmentio/encoding | MIT |
| golang.org/x/oauth2, golang.org/x/sync, golang.org/x/sys, golang.org/x/time | BSD-3-Clause |
| modernc.org/sqlite, modernc.org/libc, modernc.org/memory, modernc.org/mathutil | BSD-3-Clause. See each module’s LICENSE-* files for SQLite and other third-party notices. |
