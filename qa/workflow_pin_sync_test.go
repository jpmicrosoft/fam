package qa

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"regexp"
	"strings"
	"testing"
	"time"

	"gopkg.in/yaml.v3"
)

func TestWorkflowPinSynchronizationTrustBoundary(t *testing.T) {
	raw := repositoryFile(t, ".github", "workflows", "dependabot-workflow-pin-sync.yml")
	var document weeklyReviewDocument
	var trigger struct {
		On map[string]struct {
			Branches []string `yaml:"branches"`
			Types    []string `yaml:"types"`
		} `yaml:"on"`
	}
	if err := yaml.Unmarshal([]byte(raw), &document); err != nil {
		t.Fatal(err)
	}
	if err := yaml.Unmarshal([]byte(raw), &trigger); err != nil {
		t.Fatal(err)
	}
	target, ok := trigger.On["pull_request_target"]
	if !ok || len(trigger.On) != 1 || !reflect.DeepEqual(target.Branches, []string{"main"}) ||
		!reflect.DeepEqual(target.Types, []string{"opened", "reopened", "synchronize", "ready_for_review"}) {
		t.Fatal("synchronization must use trusted base-branch workflow code")
	}
	job := document.Jobs["synchronize"]
	if len(document.Permissions) != 0 || !reflect.DeepEqual(job.Permissions, map[string]string{
		"contents": "read", "pull-requests": "read",
	}) || job.TimeoutMinutes != 15 {
		t.Fatal("synchronization must be bounded and read-only until publication")
	}
	requireText(t, job.If,
		"github.repository == 'jpmicrosoft/fam'",
		"github.event.sender.login == 'dependabot[bot]'",
		"github.event.pull_request.user.login == 'dependabot[bot]'",
		"github.event.pull_request.head.repo.full_name == github.repository",
		"!github.event.pull_request.draft",
	)
	steps := job.Steps
	base := steps[weeklyReviewStepIndex(t, steps, "Checkout trusted base code only")]
	if base.With["ref"] != "${{ github.event.pull_request.base.sha }}" || base.With["path"] != "fam" ||
		base.With["persist-credentials"] != false {
		t.Fatal("PR code must never be checked out or executed in the privileged job")
	}
	policyIndex := weeklyReviewStepIndex(t, steps, "policy")
	compilerIndex := weeklyReviewStepIndex(t, steps, "Checkout the pinned compiler")
	regenerateIndex := weeklyReviewStepIndex(t, steps, "regenerate")
	checkIndex := weeklyReviewStepIndex(t, steps, "Check the regenerated workflow contracts")
	tokenIndex := weeklyReviewStepIndex(t, steps, "sync-token")
	publishIndex := weeklyReviewStepIndex(t, steps, "Commit only synchronized files to the unchanged PR head")
	if !(policyIndex < compilerIndex && compilerIndex < regenerateIndex && regenerateIndex < checkIndex &&
		checkIndex < tokenIndex && tokenIndex < publishIndex) {
		t.Fatal("verify data, compile, and check contracts before obtaining a write token")
	}
	compiler := steps[compilerIndex]
	if compiler.With["repository"] != "jpmicrosoft/gh-aw" ||
		compiler.With["ref"] != "${{ steps.policy.outputs.compiler }}" ||
		compiler.With["persist-credentials"] != false {
		t.Fatal("only the trusted pinned compiler may run")
	}
	token := steps[tokenIndex]
	if !reflect.DeepEqual(token.With, map[string]any{
		"client-id":                "${{ vars.CODEQL_AUTOMERGE_APP_CLIENT_ID }}",
		"private-key":              "${{ secrets.CODEQL_AUTOMERGE_APP_PRIVATE_KEY }}",
		"owner":                    "${{ github.repository_owner }}",
		"repositories":             "${{ github.event.repository.name }}",
		"permission-contents":      "write",
		"permission-pull-requests": "read",
		"permission-workflows":     "write",
	}) || strings.Count(raw, "secrets.") != 1 {
		t.Fatal("the App key must remain confined to a repository-scoped, downscoped token step")
	}
	for _, index := range []int{checkIndex, tokenIndex, publishIndex} {
		if steps[index].If != "steps.regenerate.outputs.changed == 'true'" {
			t.Fatal("only successful regeneration may reach validation and publication")
		}
	}
	if steps[publishIndex].With["github-token"] != "${{ steps.sync-token.outputs.token }}" {
		t.Fatal("publication must use the App token so the new commit triggers normal CI")
	}
	for _, step := range steps {
		if step.ContinueOnError || (step.Uses != "" && !regexp.MustCompile(`@[0-9a-f]{40}$`).MatchString(step.Uses)) {
			t.Fatal("synchronization must fail closed and use immutable action pins")
		}
		if script, ok := step.With["script"].(string); ok && strings.Contains(script, "${{") {
			t.Fatal("event data must not be interpolated into executable scripts")
		}
	}
}

func TestWorkflowPinSynchronizationBehavior(t *testing.T) {
	node, err := exec.LookPath("node")
	if err != nil {
		if os.Getenv("CI") != "" {
			t.Fatal("Node is required for workflow synchronization contracts")
		}
		t.Skip("Node is unavailable")
	}
	script, err := filepath.Abs(filepath.Join("..", "scripts", "Sync-WorkflowActionPins.cjs"))
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	command := exec.CommandContext(ctx, node, "-e", `
const assert = require('node:assert/strict');
const fs = require('node:fs');
const path = require('node:path');
const sync = require(process.argv[2]);
const directory = process.argv[1];
const source = '.github/workflows/weekly-foundry-capability-review.md';
const compiled = source.replace(/\.md$/, '.lock.yml');
const cache = '.github/aw/actions-lock.json';
const ci = '.github/workflows/ci.yml';
const revision = 'c'.repeat(40), oldSHA = 'a'.repeat(40), newSHA = 'b'.repeat(40);
const runtime = 'jpmicrosoft/gh-aw/actions/setup';
const pin = (sha, version) => '    uses: actions/setup-go@' + sha + ' # ' + version;
const oldPin = pin(oldSHA, 'v7.0.0'), newPin = pin(newSHA, 'v7.1.0');
const metadata = '# gh-aw-metadata: ' + JSON.stringify({strict: true, compiler_version: revision}) + '\n';
const write = (file, text) => {
  const full = path.join(directory, file);
  fs.mkdirSync(path.dirname(full), {recursive: true});
  fs.writeFileSync(full, text);
};
const read = file => fs.readFileSync(path.join(directory, file), 'utf8');
const fixture = () => {
  write(source, '---\nsteps:\n' + oldPin + '\n---\nKeep this example unchanged:\n' + oldPin + '\n');
  write(compiled, metadata + newPin + '\n    uses: actions/upload-artifact@' + 'e'.repeat(40) + ' # v7.0.2\n');
  write(ci, newPin + '\n');
  write(cache, JSON.stringify({entries: {
    [runtime + '@' + revision]: {repo: runtime, version: revision, sha: revision},
    'actions/upload-artifact@v7.0.1': {repo: 'actions/upload-artifact', version: 'v7.0.1', sha: 'd'.repeat(40)}
  }, containers: {fixture: {digest: 'fixture-digest'}}}, null, 2) + '\n');
};
fixture();
sync.synchronizeInputs(directory);
assert.ok(read(source).startsWith('---\nsteps:\n' + newPin + '\n---\n'));
assert.ok(read(source).endsWith(oldPin + '\n'), 'Markdown body must not change');
const locked = JSON.parse(read(cache));
assert.equal(locked.entries['actions/setup-go@v7.1.0'].sha, newSHA);
assert.equal(locked.entries['actions/upload-artifact@v7.0.2'].sha, 'e'.repeat(40), 'preserve other Dependabot bumps during compilation');
assert.equal(locked.entries['actions/upload-artifact@v7.0.1'], undefined);
assert.equal(locked.entries[runtime + '@' + revision].sha, revision);
assert.equal(locked.containers.fixture.digest, 'fixture-digest');
const stable = [read(source), read(cache)];
sync.synchronizeInputs(directory);
assert.deepEqual([read(source), read(cache)], stable, 'synchronization must be idempotent');
write(ci, pin('f'.repeat(40), 'v7.1.0') + '\n');
assert.throws(() => sync.synchronizeInputs(directory), /Conflicting action pins/);

assert.equal(sync.pinOnlyChanges(oldPin, newPin, ci).get('actions/setup-go').sha, newSHA);
for (const unsafe of [
  newPin + '\n    run: unexpected',
  newPin.replace('actions/setup-go', 'other/setup-go'),
  newPin.replace(newSHA, 'short-sha'),
  newPin.replace('v7.1.0', 'v6.0.0'),
  newPin.replace('v7.1.0', 'v7.0.0'),
  newPin.replace('    uses:', '  uses:'),
]) assert.throws(() => sync.pinOnlyChanges(oldPin, unsafe, ci));
assert.throws(() => sync.pinOnlyChanges(
  oldPin.replace('actions/setup-go', runtime), newPin.replace('actions/setup-go', runtime), compiled
), /compiler\/runtime/);

const expectedPins = sync.actionPins(newPin);
const compilerOutput = metadata + '# gh-aw-manifest: ' + JSON.stringify({
  actions: [{repo: 'actions/setup-go', sha: oldSHA, version: 'v7.0.0'},
    {repo: 'actions/setup-go', sha: newSHA, version: newSHA}],
  secrets: ['FIXTURE_SECRET'], containers: [{image: 'fixture-image'}]
}) + '\n# Custom actions used:\n#   - actions/setup-go@' + oldSHA + ' # v7.0.0\n' +
  '#   - actions/setup-go@' + newSHA + ' # ' + newSHA + '\n' +
  oldPin + '\n' + newPin.replace('v7.1.0', newSHA) + '\nrun: unchanged\n';
const reconciled = sync.reconcileCompiledPins(compilerOutput, expectedPins);
assert.deepEqual(sync.actionPins(reconciled), expectedPins);
const manifest = JSON.parse(reconciled.split('\n')[1].slice('# gh-aw-manifest: '.length));
assert.deepEqual(manifest.actions, [{repo: 'actions/setup-go', sha: newSHA, version: 'v7.1.0'}]);
assert.deepEqual(manifest.secrets, ['FIXTURE_SECRET']);
assert.deepEqual(manifest.containers, [{image: 'fixture-image'}]);
assert.ok(reconciled.endsWith('run: unchanged\n'));
assert.equal(sync.reconcileCompiledPins(reconciled, expectedPins), reconciled);
assert.throws(() => sync.reconcileCompiledPins(compilerOutput.replace(oldPin, pin(oldSHA, 'v8.0.0')), expectedPins), /downgrade/);

(async () => {
  fixture();
  write(ci, oldPin + '\n');
  write(compiled, metadata + oldPin + '\n');
  const candidates = new Map([[ci, newPin + '\n'], [compiled, metadata + newPin + '\n'],
    [source, read(source)], [cache, read(cache)]]);
  const head = 'f'.repeat(40), base = 'd'.repeat(40);
  const pr = {number: 67, state: 'open', draft: false, user: {login: 'dependabot[bot]'},
    head: {sha: head, ref: 'dependabot/github_actions/fixture', repo: {full_name: 'jpmicrosoft/fam'}},
    base: {sha: base, ref: 'main'}};
  const context = {repo: {owner: 'jpmicrosoft', repo: 'fam'},
    payload: {sender: {login: 'dependabot[bot]'}, pull_request: structuredClone(pr)}};
  let latest = structuredClone(pr), behind = 0, mutations = [], files = [ci, compiled], notices = [];
  const outputs = {};
  const core = {notice: value => notices.push(value), info: () => {}, setOutput: (key, value) => {outputs[key] = value;}};
  const github = {
    rest: {
      pulls: {get: async () => ({data: latest}), listFiles: 'files'},
      repos: {getContent: async args => {
        assert.equal(args.ref, head);
        const content = candidates.get(args.path);
        assert.notEqual(content, undefined);
        return {data: {type: 'file', encoding: 'base64', size: content.length,
          content: Buffer.from(content).toString('base64')}};
      }}
    },
    request: async (route, args) => {
      assert.equal(route, 'GET /repos/{owner}/{repo}/compare/{base}...{head}');
      assert.equal(args.base, base);
      assert.equal(args.head, head);
      return {data: {behind_by: behind}};
    },
    paginate: async () => files.map(filename => ({filename, status: 'modified'})),
    graphql: async (query, variables) => {
      assert.ok(query.includes('createCommitOnBranch'));
      mutations.push(variables.input);
      return {createCommitOnBranch: {commit: {oid: 'e'.repeat(40), url: 'https://example.invalid/fixture-commit'}}};
    }
  };
  Object.assign(process.env, {PACKAGE_ECOSYSTEM: 'github_actions', DEPENDENCY_GROUP: 'github-actions',
    DEPENDENCY_NAMES: 'actions/setup-go'});
  const options = {github, context, core};
  latest.head.sha = 'e'.repeat(40);
  await assert.rejects(sync.prepare(options, directory), /stale run/);
  latest = structuredClone(pr);
  behind = 1;
  await assert.rejects(sync.prepare(options, directory), /Rebase/);
  behind = 0;
  files = ['scripts/untrusted.cjs'];
  await assert.rejects(sync.prepare(options, directory), /Manual synchronization/);
  files = [ci, compiled];
  candidates.set(ci, newPin + '\nrun: unexpected\n');
  await assert.rejects(sync.prepare(options, directory), /Only action pin replacements/);
  candidates.set(ci, newPin + '\n');
  assert.equal(outputs.eligible, undefined, 'invalid candidates must never authorize compilation');
  await sync.prepare(options, directory);
  assert.equal(outputs.eligible, 'true');
  assert.equal(outputs.compiler, revision);
  assert.equal(read(ci), candidates.get(ci));
  sync.synchronizeInputs(directory);
  latest.head.sha = 'e'.repeat(40);
  await assert.rejects(sync.publish(options, directory), /stale run/);
  assert.equal(mutations.length, 0, 'a stale head must never be written');
  latest = structuredClone(pr);
  await sync.publish(options, directory);
  assert.equal(mutations.length, 1);
  assert.equal(mutations[0].expectedHeadOid, head, 'the API must atomically reject races');
  assert.equal(mutations[0].branch.branchName, pr.head.ref);
  assert.deepEqual(mutations[0].fileChanges.additions.map(file => file.path).sort(), [source, cache].sort());
  for (const file of mutations[0].fileChanges.additions) candidates.set(file.path, Buffer.from(file.contents, 'base64').toString('utf8'));
  await sync.publish(options, directory);
  assert.equal(mutations.length, 1, 'an unchanged candidate must not create another commit');
  assert.ok(notices.some(value => value.includes('already contains')));
  console.log('Workflow pin synchronization, trust-boundary, and stale-head regressions passed.');
})().catch(error => {console.error(error); process.exitCode = 1;});
`, t.TempDir(), script)
	output, err := command.CombinedOutput()
	if err != nil {
		t.Fatalf("workflow synchronization regressions failed: %v\n%s", err, output)
	}
	t.Log(string(output))
}
