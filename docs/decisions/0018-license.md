# ADR-0018: License the project under Apache-2.0

- **Status:** Accepted (2026-12-21)
- **Date:** 2026-12-21
- **Ticket:** LOCAL-11

## Context
The repository had no `LICENSE` file and no recorded license decision. Without one, the code is "all rights reserved" by default and nobody else may legally use or contribute to it.

Grimoire is a Go developer tool. The Go modules in `go.mod` that are in the build (checked 2026-12-21 with `go list -deps -test ./...` and each module's license file) are MIT, BSD-style or Apache-2.0, including `yaml.v3`, which is dual MIT and Apache-2.0. None is GPL, LGPL or AGPL. `spikes/` is a separate module and was not checked.

## Options considered
1. **Apache-2.0.** Permissive, with an explicit patent grant and patent-retaliation clause. Compatible with every dependency in the build.
2. **MIT.** Permissive and shorter, with no patent language.
3. **AGPL-3.0 or a source-available license (BSL, FSL).** Protects against resale or hosting, at a cost to adoption and contributions. There is no hosted or commercial offering to protect.
4. **Proprietary / unlicensed.** Nothing in the docs suggests the project is meant to stay closed.

## Decision
**Option 1: Apache-2.0** for the whole repository, including the built-in workflows and templates in `assets/`. The full text is in `LICENSE` at the repository root.

Reasons:
- The patent grant protects users and contributors, which matters for a tool that others will build workflows on.
- Contributions are licensed under the same terms unless stated otherwise (Apache-2.0 section 5), so no separate CLA is needed.
- All dependencies in the build are compatible.

## Consequences
- `LICENSE` is added at the repository root and `README.md` names the license.
- A `NOTICE` file carries the copyright line and the "originally created by" credit. Apache-2.0 section 4(d) requires anyone who redistributes Grimoire to carry its contents along (in a `NOTICE` file, in documentation, or in a display such as an About screen). This is the strongest attribution the license can enforce. Permissive licenses such as MIT have no equivalent, which is one reason for choosing Apache-2.0 over MIT.
- Binary releases should ship third-party license notices for the MIT, BSD and Apache dependencies, whose terms require attribution. No release process exists yet, so this is a follow-up when releases are set up.
- A new dependency must have a compatible license (permissive, or MPL-2.0 at most). Do not add GPL, LGPL or AGPL code.
- Changing the license later needs a new ADR that supersedes this one, and the consent of every contributor whose code is affected.

## Follow-ups
1. Check the licenses of the `spikes/` module dependencies before the spikes are published or shipped.
2. Generate third-party notices for binary releases.
3. Confirm the copyright holder name in `NOTICE` ("Juan Herrera", taken from the git config). Change it if the copyright belongs to an organization or an employer.
