# Development and Releases

Testing, CI/CD, repository layout, evaluator calibration, and release workflow.

This page is for maintainers of `fam`, not for users who only
install the executable and deploy agents. The release process provides users
with reproducible binaries, checksums, platform coverage, stable version
metadata, and evidence that the CLI behavior was qualified before publication.

## Testing

The Go/CLI release gate catches failures that a package-level unit test cannot:
cross-platform compilation, the canonical `fam` executable output contract,
shipped examples, completion generation, installer syntax, negative exit
codes, and artifact checksums.

Run the local Go/CLI release gate:

```powershell
.\scripts\Test-Release.ps1
```

The gate checks formatting, vet, all Go tests, the race detector (where
supported), a host build, executable metadata, shell completions, all shipped
manifest examples, tool catalogs, negative exit-code probes, `git diff --check`,
cross-compilations, and SHA-256 checksums.

```powershell
go test -count=1 ./...
go vet ./...
gofmt -l .                   # must print nothing
```

### Hosted Skills runtime adapters

The Go gate does not establish Python/.NET SDK compatibility or actual Skill
loading. Changes to the embedded adapters or their dependency pins also require
the real-package checks in the [Hosted Skills example](../examples/hosted-skills/README.md)
and [.NET example](../examples/hosted-skills/dotnet/README.md), including .NET
published-output execution. Use isolated dependency environments. These checks
use fake models and MCP transports; live Foundry and built-container
qualification remain separate.

Package pins and repeatable PowerShell/POSIX commands are in the examples.
The dedicated [Hosted Skills runtime CI gate](#hosted-skills-runtime-ci-gate)
is separate from the Go gate and from live qualification. Rerun affected suites
after every runtime, packaging, or dependency change, including review fixes;
a successful run against earlier source does not qualify the final tree.
Record the tested source revision, tool versions, image digests, results, and
any skips in PR or release-qualification evidence rather than maintaining a
fixed passing-test count in this guide.

Before releasing Skills changes:

1. Run the Go release gate and both real-package adapter suites against the
   final source, including strict symlink coverage and .NET publish-output
   execution. Retain their distinct evidence.
2. Check the actual application's provider registration, unchanged unrelated
   tool approvals, dependency pins, packaged artifacts, and image digest/build
   evidence where applicable. Sync/deploy output is not a runtime test.
3. Preserve the [live coverage boundary](../examples/hosted-skills/README.md#live-qualification-boundary):
   Hosted bundle/MCP passed representative checks; native Prompt creation,
   pins, and lifecycle passed but **runtime consumption failed**. Neither
   tested native request format fixed it. The explicit Copilot harness route
   required both preview features and was rejected as not enabled for the
   test subscription. Do not remove either native opt-in gate or claim a
   proven harness requirement, RBAC workaround, or implicit fallback.
4. Complete the separate security review and release approvals. Keep secrets,
   test resource/identity IDs, and local session paths out of public docs.
   Delete disposable Azure resources and identities and verify cleanup; do not
   rely on a previous qualification environment still existing.

### Dependency and secret checks

Audit the resolved Go dependencies with `govulncheck`, the installed Python
dependency environment with `pip-audit`, and .NET's direct and transitive
packages with NuGet auditing. For NuGet, explicitly enable `NuGetAudit=true`,
`NuGetAuditMode=all`, and `NuGetAuditLevel=low`, treating warnings as errors.
Record tool versions, audit scope, and full results in release evidence.

Run secret scanning separately and triage every finding. Distinguish synthetic
test fixtures from real credentials without changing tests merely to silence
a scan or treating a triaged finding as a zero-finding result. Dependency and
secret scanners do not replace review of application/runtime trust boundaries.

### Fuzzing

Eight seeded fuzz targets guard host pinning, path containment, and approval
parsing. Run one target at a time:

```powershell
go test ./internal/netcheck -run=Fuzz -fuzz=FuzzValidateHTTPSHostAcceptsOnlyAllowedHosts -fuzztime=30s
go test ./internal/trust    -run=Fuzz -fuzz=FuzzHostApprovalNeverOverMatches            -fuzztime=30s
```

### Race detector

The Go race detector is unavailable on `windows/arm64`. CI runs it on
`ubuntu-latest` as a required step.

## CI and releases

CI protects changes before merge; the release workflow turns an approved tag
into the six downloadable platform archives and checksum metadata consumed by
the installers. Keeping those stages separate prevents an unreviewed source
change from becoming a published binary.

[`../.github/workflows/ci.yml`](../.github/workflows/ci.yml) runs on pushes and
PRs to `main`: `gofmt`, `go vet`, tests, tests with `-race`, build, and
executable qualification probes. It also runs the PowerShell live-release gate
classification regressions, including check-only self-update enforcement.

The `update-native` job also runs the self-updater tests on Windows and macOS,
including replacement of a disposable running executable. Linux coverage is
part of `ci`. These tests use local fixtures, not a real release installation.

### Release source validation

For a manual rebuild, source checkouts use the fully qualified
`refs/tags/<tag>`, so a same-named branch cannot select the source. On manual
rebuilds and release-tag pushes, `ci`, `update-native`,
`hosted-skills-runtime`, and `release` share validation that:

- Checks the configured `v`-prefixed semantic release-tag form.
- Requires the exact `refs/tags/<tag>` to exist.
- Requires the checked-out `HEAD` to equal that tag's peeled commit
  (`refs/tags/<tag>^{commit}`), including annotated tags.

Validation runs before each job's tests/builds. The release job separately
checks that the source executable's version matches the tag before publication.
All checkouts in this CI/publication workflow use
`persist-credentials: false`, including the ancillary current-release-tooling
checkout used for manual rebuilds.

### Hosted Skills runtime CI gate

The independent `hosted-skills-runtime` job in
[`../.github/workflows/ci.yml`](../.github/workflows/ci.yml) runs on
`ubuntu-latest` with a 15-minute timeout. It checks the selected source or,
for a manual historical rebuild, the requested release tag:

- Uses immutable commit pins for `actions/setup-python` **v7.0.0** and
  `actions/setup-dotnet` **v6.0.0**, selecting Python **3.13** and .NET SDK
  **10.0.401**.
- Installs `internal/skillruntime/testdata/requirements.txt` and executes the
  real-package Python suite directly:
  `python -B internal/skillruntime/testdata/python_runtime_test.py -v`.
  The script's entry point rejects zero executed tests and any skipped tests;
  unittest discovery is not a substitute for this qualification command.
- Performs a non-incremental .NET Release build in runner scratch space,
  then publishes with `--no-restore`. It executes both the built and published
  assemblies with **`--self-test-require-symlinks`**; a Windows-style privilege
  skip is not accepted by this strict test mode.
- Compares the relative-file inventories and exact SHA-256 digests of every
  file under the built and published `fam_skills` directories. The inventory
  must be nonempty, and the helper digest must also match
  `internal/skillruntime/templates/FamSkillsRuntime.cs`.

The checkout does not persist Git credentials, and the job has no Azure
authentication step. Dependency setup downloads packages; the adapter tests
use fake models/transports rather than live Azure or model calls. They do not
qualify a deployed container or native Prompt consumption.

The job checks required runtime sources, helpers, pinned requirements, the
Python test script, and .NET project/MCP test inputs before toolchain setup.
Missing or empty required inputs fail the job.

The sole adapter-absence exception requires **both** a validated manual
historical rebuild of a `v0.0.x` through `v0.17.x` tag and an entirely absent
`internal/skillruntime` path. Only the adapter setup, tests, and byte comparisons
are omitted; checkout, tag validation, and the input/eligibility check still
run. An absent `runtime.go` alone, a partial or empty runtime directory, a
current-source build, or a tag push does not qualify. This exception does not
bypass the other release jobs. The static
`TestHostedSkillsReleaseQualification` contract in
[`../qa/release_contract_test.go`](../qa/release_contract_test.go) checks the
job's pins, strict tests, hash comparison, and safeguards; it is not a
substitute for executing the job.

Require a successful run against the final candidate source. Local or earlier
Linux results do not substitute for that run; after remediation, rerun the
affected checks and retain the new evidence.

### CodeQL analysis coverage

The separate [`../.github/workflows/codeql.yml`](../.github/workflows/codeql.yml)
workflow defines independent `go`, `python`, and `csharp` matrix analyses on
Linux. It is triggered by main-branch pushes and pull requests, a weekly
schedule, or manual dispatch:

| Language | Build mode | Analysis input |
|---|---|---|
| Go | `autobuild` | The Go source, using the toolchain selected by `go.mod`. |
| Python | `none` | Python source, including the embedded Skills runtime adapter; no application build step. |
| C# | `manual` | A non-incremental Release build of `examples/hosted-skills/dotnet/HostedSkills.Example.csproj` with .NET SDK **10.0.401**, which compiles the linked embedded `FamSkillsRuntime.cs` adapter. Build output stays in runner scratch space. |

CodeQL init/autobuild/analyze use the same immutable Action commit;
checkout and setup Actions are also
commit-pinned. Results use separate `/language:<language>` categories.
The workflow retains its public-visibility check: analysis runs only for a
public repository, while private repositories receive an explicit skip notice.
Default workflow permissions are `actions: read` and `contents: read`; analysis
jobs declare `contents: read` and `security-events: write`. Checkout does not
persist Git credentials.

Configuring this matrix is not evidence of a successful analysis run.
Static analysis is separate from the real-SDK runtime gate, dependency audits,
and human security review. It does not execute the Skills test suites or
establish live runtime consumption. CodeQL is a separate workflow, not another
entry in the release job's `needs` list below.

### Routine dependency updates

Dependabot opens a separate weekly `codeql` group for patch/minor updates to
the three CodeQL actions. Other Actions remain in the `github-actions` group;
major CodeQL updates use a separate `codeql-major` group and require a manual
merge. Go updates
and the coupled gh-aw compiler/runtime are not eligible for auto-merge.

[`../.github/workflows/dependabot-codeql-automerge.yml`](../.github/workflows/dependabot-codeql-automerge.yml)
verifies Dependabot metadata and signed commits, then accepts only the three
SHA/version replacements in `codeql.yml`. It waits for CI, weekly validation,
native updater checks, the Hosted Skills runtime gate, and all three CodeQL
analyses (or the explicit private-repository skip). It refuses changed PR
heads, failures, missing checks, downgrades, major updates, and unrelated edits.
Every PR commit must be verified and authored by Dependabot; maintainer-edited
PRs remain manual.
The privileged `pull_request_target` workflow never checks out PR code.

Repository auto-merge is enabled for maintainers. This automation performs a
direct squash merge through the GitHub API with the verified head SHA, never an administrator bypass
or an approval bot. It deliberately does not queue `--auto`: an authorization
must not survive a later push whose CodeQL checks have not passed this policy.
The existing `main` rules still require an up-to-date branch and successful
`ci`; no human approval is currently required. A failed or timed-out automation
run leaves the PR unmerged; rerun it after resolving the failure. A Dependabot
rebase triggers fresh validation when the PR is behind `main`.

#### One-time GitHub App setup

CodeQL bumps change workflow files. The built-in `GITHUB_TOKEN` cannot merge
those changes because it cannot be granted the separate **Workflows** permission.
Validation therefore uses a read-only built-in token; only after the policy
passes does the workflow create a short-lived GitHub App token for the merge.
The action restricts that token to this repository and revokes it at job end.

1. [Register a private GitHub App](https://github.com/settings/apps/new) under the
   repository owner. Use the repository URL as its homepage, disable webhooks,
   and do not enable user authorization/OAuth or device flow.
2. Grant repository **Contents: Read and write**, **Pull requests: Read and write**,
   and **Workflows: Read and write**. Leave other optional permissions disabled.
   Install it for **only `jpmicrosoft/fam`**. Do not add the App to branch-protection
   or ruleset bypass lists.
3. Generate a private key. Store the App's **Client ID** in repository Actions
   variable `CODEQL_AUTOMERGE_APP_CLIENT_ID`, and the complete downloaded PEM in
   repository Actions secret `CODEQL_AUTOMERGE_APP_PRIVATE_KEY`. Do not put the
   private key in Git, chat, or a Dependabot secret, and do not reuse other tokens.

For example, substitute your Client ID and the local path to the downloaded key:

```powershell
gh variable set CODEQL_AUTOMERGE_APP_CLIENT_ID --repo jpmicrosoft/fam --body '<APP_CLIENT_ID>'
Get-Content -Raw 'C:\path\to\downloaded-app-key.pem' |
    gh secret set CODEQL_AUTOMERGE_APP_PRIVATE_KEY --repo jpmicrosoft/fam
```

The workflow must be merged to `main`, and the App installed and configured,
before unattended merges work. Missing credentials or permissions fail the
token/merge step explicitly; there is no fallback to an unrelated credential
or an administrator merge. Existing mixed dependency PRs remain manual.

Workflow contracts validate full 40-character SHA pins and a shared CodeQL
revision rather than hard-coding a particular dependency release. Keep the
special compiler/runtime and gateway compatibility contracts: those are
intentional coordinated pins, not ordinary action-version assertions.

#### Keeping authoring and compiled action pins synchronized

Dependabot updates YAML workflows, but the weekly review's authoritative
Markdown frontmatter and compiler action cache must agree with those updates.
[`../.github/workflows/dependabot-workflow-pin-sync.yml`](../.github/workflows/dependabot-workflow-pin-sync.yml)
handles the `github-actions` group after this workflow is merged to `main`.
It verifies Dependabot metadata and accepts only forward, full-SHA action-pin
replacements in existing workflow YAML. It checks out **base-branch code**, not
PR code, and copies only those validated pin replacements into that checkout.
The pinned fork compiler then regenerates the weekly review without inference.

The synchronization script updates Markdown frontmatter and seeds
`.github/aw/actions-lock.json` from the generated workflow's actual action pins.
Some pinned-compiler templates still bypass that cache, so the script also
reconciles only action references and their generated manifest/comment entries
after compilation. This preserves existing dependency updates without changing
other generated behavior, the compiler/runtime revision, or the container pins.
The existing Go readiness contract remains in place; do not weaken it to
accommodate drift.

After the workflow contracts pass, the existing CodeQL App creates a commit
containing only the Markdown source, generated weekly workflow, and action lock.
Its synchronization token is restricted to this repository with Contents and
Workflows write access and Pull requests read access. The API requires the exact
validated PR head, so a concurrent push cannot be overwritten. The App commit
triggers normal PR checks; it does not merge, approve, or bypass protections.
App-originated events do not recursively run synchronization. The existing
`CODEQL_AUTOMERGE_APP_*` credential names and CodeQL-only merge policy are unchanged.

An out-of-date branch, non-pin edits, compiler/runtime changes, or an edited PR
that also changes authoring/generated metadata requires manual synchronization.
Rebase and use the pinned-compiler procedure below; failures remain explicit.
Checks on the initial Dependabot commit can fail before the synchronization
commit starts a fresh CI run.

### Release job

The `release` job in
[`../.github/workflows/ci.yml`](../.github/workflows/ci.yml) runs only after the
same tagged source passes **`ci`, `update-native`, and
`hosted-skills-runtime`**. Historical rebuilds from before the updater existed
skip its native tests; the separate adapter exception is described above.
The release job cross-compiles six CGO-free targets,
packages the `fam` executable with `LICENSE` and `THIRD_PARTY_NOTICES.txt`,
generates `SHA256SUMS`, conditionally attests build provenance, and creates the
GitHub release.

The runtime-absence exception is limited to the validated manual historical
rebuilds described above; deleting current qualification inputs cannot turn the
required runtime gate into a successful skip.

`fam update` consumes the same release archives and `SHA256SUMS` as the
installers. Keep the root `fam`/`fam.exe` archive entry, platform asset naming,
and exact checksum filenames compatible with the updater. An archive hash is
verified before extraction; provenance attestation verification is not part
of the self-update command.

The **0.18.0** release was published on **2026-10-01 (UTC)**. Its archives,
checksums, and dependency notices are available on the
[release page](https://github.com/jpmicrosoft/fam/releases/tag/v0.18.0).
[`../internal/config/config.go`](../internal/config/config.go) controls the
compiled version and declares **0.18.0**. For each subsequent release,
maintainers must verify the final executable's `fam version` output and complete
release qualification before tagging. Candidate documentation alone is not
evidence that release assets exist.

## Weekly Foundry capability review

[`../.github/workflows/weekly-foundry-capability-review.md`](../.github/workflows/weekly-foundry-capability-review.md)
defines a GitHub Agentic Workflow that runs every Wednesday at 10:00 AM
`America/New_York` and can also be started manually. Its compiled, executable
workflow is
[`../.github/workflows/weekly-foundry-capability-review.lock.yml`](../.github/workflows/weekly-foundry-capability-review.lock.yml).

The agent job has read-only repository permissions. It compares FAM with
allowlisted Microsoft Learn pages and Microsoft-owned REST, SDK, and sample
repositories. It may edit only FAM implementation, tests, schemas, examples,
and documentation. Only the generated `safe_outputs` job can push a branch and
open one draft pull request against `main`; it cannot merge or publish a
release. Runs without a validated high-confidence change do not create an empty
pull request.

Web access allows Microsoft Learn and `raw.githubusercontent.com` alongside the
standard network defaults. Raw GitHub downloads support direct inspection of
generated API specifications and other approved Microsoft source files; prefer
commit-pinned URLs when available. This is a hostname-wide firewall allowance,
not repository-level filtering. The GitHub MCP repository allowlist does not
apply to direct web requests, so the workflow's approved-source requirement
still governs which raw URLs the agent should use.

Before inference, trusted setup installs Go from `go.mod`, downloads and verifies
the module dependencies, and compiles the packages and tests with downloads
disabled. The sandbox inherits the selected toolchain and explicitly mounts
`GOMODCACHE` read-only and `GOCACHE` read-write at their prepared host paths.
Passing their environment variables alone does not expose those directories
inside the container. Custom mounts use Actions `env` expressions because the
compiler quotes plain shell-variable references literally. These mounts expose
only the two Go caches, not the runner's entire home directory.
Automatic toolchain switching, module downloads,
and module-file updates remain disabled during inference. Setup failures stop
the agent before it spends inference credits. The agent also checks compilation
inside the sandbox before researching sources or making changes.

The opt-in `go-repository` profile removes general shell access, CLI proxies,
and task/subagent tools. Inspection uses native `view`, `grep`, and `glob`;
remote evidence uses native GitHub MCP tools and `web_fetch`. Before inference,
the driver verifies and locks the actual tool catalog, including the canonical
MCP names used by SDK permission requests.
SDK dependencies live outside the reviewed checkout in the existing read-only
runtime mount, so setup does not dirty the Go repository.

The single `go_repository` tool provides fixed `status`, `diff`, `prepare_branch`,
`format`, `readiness`, `validate`, and `commit` operations. Only branch preparation
accepts a branch name; no operation accepts arbitrary commands or environment
overrides. Go validation runs against an owned copy of the exact publication
tree inside AWF, so excluded edits and ignored files cannot satisfy checks for
code that will not be committed. Formatting, fresh tests, vet, and build must
succeed before a local commit; changing the files afterward requires validation
again. Child processes have bounded execution/output; their environments omit
SDK/provider credentials, and build output stays outside the worktree.

Validation failures remain native SDK failures, with bounded, sanitized
diagnostics rather than a generic tool error. Command failures retain labeled
stdout and stderr; integrity failures identify relative paths that changed or
appeared. The serialized SDK failure is limited to 8 KiB, and driver logs retain
the useful sections. Failed validation cannot authorize a later commit without
a fresh successful validation.

Tests must also leave the checkout unchanged, including ignored operational
files. Current-source CI checks this after the normal and race suites; historical
release rebuilds retain their original test behavior. Tests invoking
receipt-writing commands must pass a receipt path inside `t.TempDir()`, even
when testing cancellation: cancelled operations still write audit receipts.

A separate `weekly-review-validation` CI job also runs the fixed repository
runtime against the full FAM candidate and its compiled publication policy.
It reads the matching compiler/runtime pin, installs dependencies outside the
FAM checkout, and executes tests, vet, build, and projected-tree checks without
creating an inference session. This catches repository-specific validation
failures before a paid review; it is not a live AI review or an AWF network test.

The Copilot SDK driver aborts on the first permission denial, with inference
retries disabled and the existing 1,000-AI-credit limit. The agent must not retry,
simplify the command, switch tools, or attempt another reporting call after
denial; the runtime records that failure. Unavailable prerequisites or sources
and failed validation also require stopping, not runner repair or alternate
package mirrors. These controls do not broaden the tool or network allowlists.

Completion is recorded through native MCP tools, not a CLI or final assistant
text. A finished review with no PR calls `safeoutputs-noop` with a `COMPLETE:`
message; an incomplete review uses `BLOCKED:` with the actual failure. After
`validate` and `commit`, a real PR is declared through
`safeoutputs-create_pull_request` with structured title, body, and branch
arguments. Bare tool names, shell redirection, and temporary JSON submission
files are not used.

A trusted inline post-step checks `/tmp/gh-aw/agent_output.json` after ingestion
and before both agent-artifact uploads. It accepts a nonblank `COMPLETE:` no-op
or a PR declaration with title, body, and an allowed automation branch; a PR
number or URL is not required before publication. Missing, malformed, blocked,
diagnostic-only, duplicate, or ingestion-error output fails the agent job.
The input is limited to 1 MiB, and errors never print raw payloads. The gate
does not execute agent-modifiable worktree code, rewrite outputs, or discard
patches. It skips after an earlier failure so the original diagnostic stays
primary. This verifies the completion protocol, not the truth of the agent's
research. QA executes the inline validator with Node, which is required in CI.

The detection job runs only when the agent produced safe outputs or a patch.
This job-level guard avoids the gh-aw v0.88.4 skipped-detection conclusion bug
that reports a missing detector even though installation was intentionally
skipped. Real outputs and patches still go through the existing threat detector;
safe-output publication still requires successful detection. Agent failures
remain visible in the run and the framework's failure reporting.

The repository requires these Actions secrets:

| Secret | Purpose | Minimum scope |
|---|---|---|
| `COPILOT_GITHUB_TOKEN` | Copilot inference | Fine-grained PAT with account-level **Copilot Requests: Read** |
| `GH_AW_CI_TRIGGER_TOKEN` | Trigger normal CI for the generated PR | Fine-grained PAT limited to this repository with **Contents: Read and write** |

The repository Actions settings must also allow GitHub Actions to create pull
requests.

### Pinned gh-aw fork

All gh-aw workflows currently use
[`jpmicrosoft/gh-aw` at `a5e64668db`](https://github.com/jpmicrosoft/gh-aw/commit/a5e64668dbc0a4ea93cc0733ee3adf3aec1ebe47).
The fork retains the scoped Git permission and bounded SDK-shutdown fixes, plus
`CHANGELOG.md` protection by basename so nested changelog edits still block
publication. It also adds the opt-in native Go repository profile described
above. The rollout removes the model-facing shell without broadening network
access, raising budgets, or weakening publication/recovery policy.

The weekly review is FAM's only MCP-enabled workflow. Upstream
`github/gh-aw-mcpg` v0.4.24 includes the native SDK protocol-negotiation fix
while retaining the authenticated, stateful MCP handshake. Strict mode rejects
`sandbox.mcp.container` and `sandbox.mcp.version` overrides, so
`.github/workflows/aw.json` maps the compiler's exact default gateway reference
to upstream source commit `b9c9d53ee33b317535ab934344aba3345ea5824c`
and its published SHA-256 digest. Predownload and gateway startup therefore use
the same immutable official image without disabling strict compilation or
changing the compiler's global defaults.

This is repository-wide configuration. QA rejects the gateway override in any
other workflow; revisit the mapping before adding another MCP-enabled workflow.

Before updating the gateway tag and digest, confirm anonymous registry access and
an official release whose source contains the stateful negotiation fix. Confirm
that the release builds the baked GitHub guard and multi-platform image, then
retain the exact source revision and image digest in the contract test. A live
weekly review is a separate operation that consumes inference credits.

The compiler and setup runtime must come from the same commit. The fix is on
the fork's `main`, but compilation pins the full commit SHA rather than a moving
branch. The installed upstream `gh aw` extension is not used for regeneration.
The fork compiler requires Go 1.26.7 or later.

The weekly workflow explicitly pins Copilot CLI `1.0.83`, which implements the
protocol expected by its bundled SDK. Omitting this version lets the runtime
consult the moving compatibility matrix and install a newer, incompatible CLI.

From the FAM checkout, set `$ghAwSource` to a separate, clean checkout of the
fork at the pinned commit. The example uses the sibling checkout created during
setup. Build the compiler with its source revision recorded, then synchronize
and regenerate the weekly review:

```powershell
$ghAwSource = '..\gh-aw'
$forkCommit = 'a5e64668dbc0a4ea93cc0733ee3adf3aec1ebe47'
if ((git -C $ghAwSource rev-parse HEAD) -ne $forkCommit) {
    throw "Check out gh-aw commit $forkCommit before compiling."
}
if (git -C $ghAwSource status --porcelain) {
    throw 'Build the compiler from a clean fork checkout.'
}
go -C $ghAwSource build -ldflags "-X main.version=$forkCommit" -o gh-aw.exe .\cmd\gh-aw
if ($LASTEXITCODE -ne 0) { throw 'Failed to build the pinned gh-aw compiler.' }

node .\scripts\Sync-WorkflowActionPins.cjs "$ghAwSource\gh-aw.exe"
if ($LASTEXITCODE -ne 0) { throw 'Agentic workflow compilation failed.' }
```

The helper verifies the compiler version, synchronizes authoring pins and the
action cache, and invokes strict compilation with the `/actions` suffix required
by the source fork's directory layout. The
generated setup references must resolve to
`jpmicrosoft/gh-aw/actions/setup@a5e64668dbc0a4ea93cc0733ee3adf3aec1ebe47`.

The helper retains the requested action pins when compiler templates use older
embedded defaults, updates the generated action manifest, and normalizes banner
comment whitespace and line endings. A second run must produce no changes.
Do not edit other generated workflow behavior by hand.

Commit the generated `.lock.yml` and `.github/aw/actions-lock.json` together.
Dependabot ignores this runtime because independent pin updates can select
scripts that do not match the compiler. Ignore both the repository name,
`jpmicrosoft/gh-aw`, and subdirectory actions, `jpmicrosoft/gh-aw/actions/*`.
Dependabot's parser can name SHA-pinned subdirectory actions by their full
action path, so the repository-only rule is insufficient coverage.
The workflow contract test requires both ignore rules and keeps the compiler
metadata, every setup reference, and the action lock on the fixed fork revision.
It also enforces the unchanged changelog protection and patch-exclusion policy
in both generated configuration copies.

To adopt a newer fork commit or return to an upstream release, regenerate with
the matching compiler and update the runtime contract and Dependabot ignore
rules in the same change. Do not replace only the setup SHA.

## Repository layout

```text
cmd/                            CLI commands, preflight, deploy transaction, trust wiring
internal/agentdiff/             Canonical remote drift comparison
internal/arm/                   Cloud-aware ARM URL construction
internal/azcloud/               AzureCloud profile and unsupported-cloud rejection boundary
internal/botservice/            Azure Bot Service and Teams channel ensure
internal/cliout/                Text, JSON, YAML, and error-envelope output
internal/config/                Manifest loading, validation, resolution, version metadata
internal/connection/            Generic and APIM-specific project connection lifecycle
internal/errors/                Typed error kinds and stable exit-code mapping
internal/foundry/               Foundry prompt-agent, Toolbox, Memory, and Skills REST clients
internal/grounding/             Managed document validation, hashing, ownership metadata
internal/hosted/                Hosted Agent azure.yaml validation, azd orchestration, scaffold
internal/hostedautopilot/       Experimental Autopilot sample wrapper
internal/hostedskills/          Hosted Skill declarations, synchronization, artifact/image provenance
internal/httpx/                 Safe bounded retries and request diagnostics
internal/legacyapp/             Legacy Agent Application ARM client
internal/m365publish/           Microsoft 365 publish request client
internal/memory/                Preview Memory manifest parsing
internal/netcheck/              URL host pinning and rooted file containment
internal/project/               Foundry project control-plane operations
internal/publication/           Microsoft 365 publication config schema and loader
internal/receipt/               Atomic, redacted deployment receipts (v1 and v2)
internal/redact/                Central credential redaction
internal/secret/                APIM secret source resolution
internal/skillruntime/          Embedded Python/.NET Skills providers and real-package checks
internal/skills/                Instructions-only Skill package/reference validation
internal/tools/                 Direct-tool and Toolbox translation and destination extraction
internal/trust/                 Operator destination approvals (exact, fail-closed)
schema/                         Canonical embedded manifest, publication, and Hosted Skills JSON Schemas
examples/                       Example manifests, referenced files, and Hosted Skills integration guides
qa/                             Live release qualification matrix templates
scripts/                        Offline and live release qualification runners
.github/workflows/              CI and release automation
docs/                           Detailed reference documentation
docs/ci-templates/              Inert GitHub Actions workflow templates
```

## Evaluator calibration and agent acceptance

Evaluator calibration is **release tooling**, not a supported CLI command. It
requires Python 3.12, pinned SDK dependencies, and creates billed Foundry runs.

```powershell
python -m pip install -r qa\evaluator-calibration\requirements.txt
.\scripts\Invoke-LiveEvaluatorCalibration.ps1 -ProjectEndpoint "https://..." -Model "gpt-5-mini"
.\scripts\Invoke-LiveAgentAcceptance.ps1 -Manifest "path\to\agent.yaml" -ProjectEndpoint "https://..." -Model "gpt-5-mini"
```

## Live release qualification

```powershell
Copy-Item qa\live-release.example.json qa\live-release.local.json
.\scripts\Invoke-LiveRelease.ps1 -Config qa\live-release.local.json -RunOnline -AllowMutations -RequireAllCommands
```

| Gate | Required switch | Operations |
|---|---|---|
| `offline` | none | Local validation, planning |
| `online-read` | `-RunOnline` | Inspection, diagnostics, dry runs |
| `mutation` | `-RunOnline -AllowMutations` | Deployment, reversible changes |
| `destructive` | `-RunOnline -AllowMutations -AllowDestructive` | Real deletion in disposable resources |

The matrix permits only `update --check` (`online-read`); applying a self-update
is rejected even with mutation authorization, so qualification cannot replace
the executable under test. The example matrix excludes this command in favor
of native disposable-executable tests; replace that exclusion with a check-only
scenario if release availability is part of your acceptance criteria.

## Release workflow

1. Prepare `Version` in `internal/config/config.go`, the dated changelog section,
   and all version/status documentation together. Preserve existing changelog
   history and move accumulated `Unreleased` entries into the candidate.
2. Complete the release gate, feature-specific qualification, separate security
   review, and release approvals against the final tree.
3. Land the reviewed changes on `main` with CI green. Until publication, keep
   the candidate's **not tagged/published** status explicit.
4. Only after approval, push tag `vX.Y.Z`; the workflow rejects mismatched tags.
5. The workflow cross-compiles, checksums, and publishes a GitHub release.
   Update public release-status statements only after that outcome is confirmed.
