"use strict";

const assert = require("node:assert/strict");
const fs = require("node:fs");
const path = require("node:path");
const { execFileSync, spawnSync } = require("node:child_process");
const { pinnedRuntime } = require("./Test-WeeklyReviewValidation.cjs");

const root = path.resolve(__dirname, "..");
const sourceFile = ".github/workflows/weekly-foundry-capability-review.md";
const compiledFile = sourceFile.replace(/\.md$/, ".lock.yml");
const cacheFile = ".github/aw/actions-lock.json";
const publicationFiles = [sourceFile, compiledFile, cacheFile];
const pinLine = /^([ \t]*(?:- )?uses: )([\w.-]+\/[\w./-]+)@([0-9a-f]{40}) # (v\d+\.\d+\.\d+)([ \t]*(?:\(source v[\d.]+\))?)$/;
const normalize = (text) => text.replaceAll("\r\n", "\n");
const localPath = (directory, file) => path.join(directory, ...file.split("/"));

function read(directory, file) {
  const filename = localPath(directory, file);
  const stat = fs.lstatSync(filename);
  assert.ok(stat.isFile() && stat.size <= 1024 * 1024, `Invalid workflow input: ${file}`);
  return normalize(fs.readFileSync(filename, "utf8"));
}

function addPin(pins, pin) {
  if (pins.has(pin.repo)) {
    assert.deepEqual(pins.get(pin.repo), pin, `Conflicting action pins for ${pin.repo}`);
  }
  pins.set(pin.repo, pin);
}

function actionPins(text) {
  const pins = new Map();
  for (const line of text.split("\n")) {
    const match = pinLine.exec(line);
    if (match) addPin(pins, { repo: match[2], sha: match[3], version: match[4] });
  }
  return pins;
}

function compareVersions(left, right) {
  const parts = (version) => {
    assert.match(version, /^v\d+\.\d+\.\d+$/, "Action versions must be full releases");
    const result = version.slice(1).split(".").map(Number);
    assert.ok(result.every(Number.isSafeInteger), "Invalid action version");
    return result;
  };
  const a = parts(left), b = parts(right);
  for (let i = 0; i < a.length; i++) {
    if (a[i] !== b[i]) return a[i] > b[i] ? 1 : -1;
  }
  return 0;
}

function pinOnlyChanges(before, after, filename) {
  const oldLines = normalize(before).split("\n"), newLines = normalize(after).split("\n");
  assert.equal(newLines.length, oldLines.length, `Only action pin replacements are allowed: ${filename}`);
  const changes = new Map();
  for (let i = 0; i < oldLines.length; i++) {
    if (oldLines[i] === newLines[i]) continue;
    const old = pinLine.exec(oldLines[i]), next = pinLine.exec(newLines[i]);
    assert.ok(old && next && old[1] === next[1] && old[2] === next[2] && old[5] === next[5],
      `Non-pin change requires manual synchronization: ${filename}:${i + 1}`);
    assert.ok(!/^jpmicrosoft\/gh-aw(?:\/|$)/.test(next[2]), "The compiler/runtime must be updated together manually");
    assert.ok(old[3] !== next[3] && compareVersions(next[4], old[4]) > 0,
      `Only forward version updates are eligible: ${filename}:${i + 1}`);
    addPin(changes, { repo: next[2], sha: next[3], version: next[4] });
  }
  assert.ok(changes.size > 0, `No action pin replacements found: ${filename}`);
  return changes;
}

function synchronizeInputs(directory = root) {
  pinnedRuntime(directory);
  const pins = new Map();
  for (const filename of fs.readdirSync(localPath(directory, ".github/workflows")).sort()) {
    if (!filename.endsWith(".yml")) continue;
    for (const pin of actionPins(read(directory, `.github/workflows/${filename}`)).values()) {
      addPin(pins, pin);
    }
  }
  const compiledPins = actionPins(read(directory, compiledFile));
  const source = read(directory, sourceFile);
  const boundary = source.indexOf("\n---\n", 4);
  assert.ok(source.startsWith("---\n") && boundary >= 0, "Weekly review YAML frontmatter is missing");
  const frontmatter = source.slice(0, boundary).split("\n").map((line) => {
    const match = pinLine.exec(line);
    if (!match) return line;
    const pin = pins.get(match[2]);
    assert.ok(pin && compiledPins.has(match[2]), `Source action is absent from the compiled workflow: ${match[2]}`);
    assert.ok(compareVersions(pin.version, match[4]) >= 0, `Refusing to downgrade ${pin.repo}`);
    return `${match[1]}${pin.repo}@${pin.sha} # ${pin.version}${match[5]}`;
  }).join("\n");
  const cache = JSON.parse(read(directory, cacheFile));
  for (const pin of compiledPins.values()) {
    const key = `${pin.repo}@${pin.version}`;
    for (const [oldKey, entry] of Object.entries(cache.entries)) {
      if (entry.repo !== pin.repo || oldKey === key) continue;
      assert.ok(compareVersions(pin.version, entry.version) >= 0, `Refusing to downgrade cached ${pin.repo}`);
      delete cache.entries[oldKey];
    }
    if (cache.entries[key]?.sha !== pin.sha) cache.entries[key] = pin;
  }
  cache.entries = Object.fromEntries(Object.keys(cache.entries).sort().map((key) => [key, cache.entries[key]]));
  fs.writeFileSync(localPath(directory, sourceFile), frontmatter + source.slice(boundary));
  fs.writeFileSync(localPath(directory, cacheFile), JSON.stringify(cache, null, 2) + "\n");
  return compiledPins;
}

function reconcileCompiledPins(text, pins) {
  const generatedPin = /^([ \t]*(?:- )?uses: |#   - )([\w.-]+\/[\w./-]+)@([0-9a-f]{40}) # (v\d+\.\d+\.\d+|[0-9a-f]{40})([ \t]*(?:\(source v[\d.]+\))?)$/;
  const prefix = "# gh-aw-manifest: ";
  let manifests = 0;
  const compiled = normalize(text).split("\n").map((line) => {
    if (line.startsWith(prefix)) {
      manifests++;
      const manifest = JSON.parse(line.slice(prefix.length));
      const actions = new Map();
      for (const action of manifest.actions) {
        const pin = pins.get(action.repo);
        const entry = pin ? { ...action, sha: pin.sha, version: pin.version } : action;
        actions.set(`${entry.repo}@${entry.sha}`, entry);
      }
      manifest.actions = [...actions.values()];
      return prefix + JSON.stringify(manifest);
    }
    const match = generatedPin.exec(line), pin = match && pins.get(match[2]);
    if (!pin) return line;
    if (match[4].startsWith("v")) {
      assert.ok(compareVersions(pin.version, match[4]) >= 0, `Refusing to downgrade generated ${pin.repo}`);
    } else {
      assert.equal(match[3], pin.sha, `Unexpected generated SHA for ${pin.repo}`);
    }
    return `${match[1]}${pin.repo}@${pin.sha} # ${pin.version}${match[5]}`;
  }).join("\n").replace(/^# Custom actions used:\n((?:#   - [^\n]*\n)+)/m, (_, lines) =>
    "# Custom actions used:\n" + [...new Set(lines.trimEnd().split("\n"))].join("\n") + "\n"
  ).replace(/^(#[^\r\n]*?)[ \t]+$/gm, "$1");
  assert.equal(manifests, 1, "Compiled action manifest is missing or duplicated");
  assert.deepEqual(actionPins(compiled), pins, "Compilation changed the requested action set");
  return compiled;
}

async function currentPullRequest(github, context) {
  const event = context.payload.pull_request;
  const repository = `${context.repo.owner}/${context.repo.repo}`;
  assert.equal(repository, "jpmicrosoft/fam");
  assert.equal(context.payload.sender.login, "dependabot[bot]");
  assert.ok(Number.isSafeInteger(event.number) && event.number > 0);
  assert.match(event.head.sha, /^[0-9a-f]{40}$/);
  const { data: pr } = await github.rest.pulls.get({ ...context.repo, pull_number: event.number });
  assert.ok(pr.state === "open" && !pr.draft && pr.user.login === "dependabot[bot]",
    "Only open, non-draft Dependabot PRs are eligible");
  assert.ok(pr.head.repo.full_name === repository && pr.base.ref === "main" &&
    pr.head.ref.startsWith("dependabot/github_actions/"), "Unexpected PR repository or branch");
  assert.ok(pr.head.sha === event.head.sha && pr.base.sha === event.base.sha &&
    pr.head.ref === event.head.ref, "PR head or base changed; refusing a stale run");
  return pr;
}

async function candidateFile(github, context, pr, file) {
  const { data } = await github.rest.repos.getContent({ ...context.repo, path: file, ref: pr.head.sha });
  assert.ok(data.type === "file" && data.encoding === "base64" && data.size <= 1024 * 1024,
    `Invalid candidate file: ${file}`);
  return normalize(Buffer.from(data.content, "base64").toString("utf8"));
}

async function prepare({ github, context, core }, directory = root) {
  if (process.env.PACKAGE_ECOSYSTEM !== "github_actions" || process.env.DEPENDENCY_GROUP !== "github-actions") {
    core.notice("Pin synchronization only handles the github-actions Dependabot group.");
    return;
  }
  const pr = await currentPullRequest(github, context);
  const { data: comparison } = await github.request("GET /repos/{owner}/{repo}/compare/{base}...{head}", {
    ...context.repo, base: pr.base.sha, head: pr.head.sha,
  });
  assert.equal(comparison.behind_by, 0, "Rebase this PR onto main before synchronizing pins");
  const files = await github.paginate(github.rest.pulls.listFiles, { ...context.repo, pull_number: pr.number, per_page: 100 });
  assert.ok(files.length > 0 && files.length <= 20, "Unexpected dependency update size");
  const names = new Set((process.env.DEPENDENCY_NAMES || "").split(",").map((name) => name.trim()));
  const candidates = new Map(), updates = new Map();
  for (const file of files) {
    assert.ok(file.status === "modified" && /^\.github\/workflows\/[\w-]+(?:\.lock)?\.yml$/.test(file.filename),
      `Manual synchronization required for changes to ${file.filename}`);
    const before = read(directory, file.filename);
    const after = await candidateFile(github, context, pr, file.filename);
    for (const pin of pinOnlyChanges(before, after, file.filename).values()) {
      assert.ok(names.has(pin.repo), `Action is absent from verified Dependabot metadata: ${pin.repo}`);
      addPin(updates, pin);
    }
    candidates.set(file.filename, after);
  }
  const compiledPins = actionPins(read(directory, compiledFile));
  if (![...updates.keys()].some((repo) => compiledPins.has(repo))) {
    core.notice("This PR does not update an action used by the compiled weekly review.");
    return;
  }
  const revision = pinnedRuntime(directory);
  // Only vetted action-pin data is copied; scripts and authoring input stay on the trusted base.
  for (const [file, content] of candidates) fs.writeFileSync(localPath(directory, file), content);
  core.setOutput("compiler", revision);
  core.setOutput("eligible", "true");
}

async function publish({ github, context, core }, directory = root) {
  const pr = await currentPullRequest(github, context);
  const additions = [];
  for (const file of publicationFiles) {
    const content = read(directory, file);
    if (content !== await candidateFile(github, context, pr, file)) {
      additions.push({ path: file, contents: Buffer.from(content).toString("base64") });
    }
  }
  if (!additions.length) {
    core.notice("The PR already contains the synchronized workflow.");
    return;
  }
  const result = await github.graphql(`
    mutation($input: CreateCommitOnBranchInput!) {
      createCommitOnBranch(input: $input) { commit { oid url } }
    }`, {
    input: {
      branch: { repositoryNameWithOwner: `${context.repo.owner}/${context.repo.repo}`, branchName: pr.head.ref },
      expectedHeadOid: pr.head.sha,
      message: { headline: "chore(deps): synchronize compiled workflow action pins" },
      fileChanges: { additions },
    },
  });
  assert.match(result.createCommitOnBranch.commit.oid, /^[0-9a-f]{40}$/);
  core.info(`Synchronized pins: ${result.createCommitOnBranch.commit.url}`);
}

function main() {
  assert.equal(process.argv.length, 3, "Usage: node scripts/Sync-WorkflowActionPins.cjs <pinned-gh-aw-executable>");
  const compiler = path.resolve(process.argv[2]);
  const revision = pinnedRuntime();
  const result = spawnSync(compiler, ["--version"], { encoding: "utf8", timeout: 30_000 });
  if (result.error) throw result.error;
  assert.equal(result.status, 0, `Cannot read compiler version: ${result.stderr}`);
  const version = (result.stdout + result.stderr).trim();
  assert.equal(version, `gh aw version ${revision}`, "Compiler executable does not match the pinned runtime");
  const before = new Map(publicationFiles.map((file) => [file, read(root, file)]));
  const pins = synchronizeInputs();
  execFileSync(compiler, [
    "compile", "weekly-foundry-capability-review", "--strict", "--approve", "--validate", "--no-check-update",
    "--action-mode", "action", "--actions-repo", "jpmicrosoft/gh-aw/actions", "--action-tag", revision,
  ], { cwd: root, stdio: "inherit", timeout: 300_000 });
  // Some pinned-compiler templates bypass its action cache; retain the reviewed dependency pins.
  const compiled = reconcileCompiledPins(read(root, compiledFile), pins);
  fs.writeFileSync(localPath(root, compiledFile), compiled);
  const changed = publicationFiles.filter((file) => before.get(file) !== read(root, file));
  console.log(JSON.stringify({ compiler: revision, changed }));
  if (process.env.GITHUB_OUTPUT) fs.appendFileSync(process.env.GITHUB_OUTPUT, `changed=${changed.length > 0}\n`);
}

module.exports = { actionPins, pinOnlyChanges, synchronizeInputs, reconcileCompiledPins, prepare, publish };

if (require.main === module) {
  try {
    main();
  } catch (error) {
    console.error(`Workflow pin synchronization failed: ${error.message}`);
    process.exitCode = 1;
  }
}
