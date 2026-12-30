# Third-Party Notices

FRR Control Plane's own source code is licensed under the [MIT License](LICENSE). It uses the
third-party components below, each under its own license. This file does not change the license of
FRR Control Plane's own code; follow the links for the exact terms.

## Container image

The image in `Dockerfile` is built on the official
[FRRouting image](https://quay.io/repository/frrouting/frr) (`quay.io/frrouting/frr:10.2.1`). FRRouting
is licensed under **GPL-2.0-or-later**, with some parts under other GPL-compatible licenses. The agent
runs alongside FRR as a separate program and talks to it through `vtysh`; it is not linked into FRR.
FRR's source is available at <https://github.com/FRRouting/frr>. The image's Alpine Linux packages keep
their own licenses.

## Go modules (agent)

| Module | License |
|---|---|
| [modernc.org/sqlite](https://gitlab.com/cznic/sqlite), `modernc.org/libc`, `mathutil`, `memory` | BSD-3-Clause |
| [github.com/google/uuid](https://github.com/google/uuid) | BSD-3-Clause |
| [github.com/remyoudompheng/bigfft](https://github.com/remyoudompheng/bigfft) | BSD-3-Clause |
| [golang.org/x/sys](https://go.googlesource.com/sys) | BSD-3-Clause |
| [github.com/dustin/go-humanize](https://github.com/dustin/go-humanize) | MIT |
| [github.com/mattn/go-isatty](https://github.com/mattn/go-isatty) | MIT |
| [github.com/ncruces/go-strftime](https://github.com/ncruces/go-strftime) | MIT |

## Dashboard (`dashboard/`)

| Package | License | Notes |
|---|---|---|
| [Cytoscape.js](https://github.com/cytoscape/cytoscape.js) | MIT | Bundled; draws the graph |
| [Svelte](https://github.com/sveltejs/svelte) | MIT | Compiled into the bundle |
| [Vite](https://github.com/vitejs/vite), [Playwright](https://github.com/microsoft/playwright) | MIT, Apache-2.0 | Build and test only |
