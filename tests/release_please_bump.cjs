// Applies the version updates that release-please-config.json asks for to a copy of the repository,
// with release-please's own updaters, so the version check can read what a release pull request would write.
// Usage: node release_please_bump.cjs <release-please package dir> <tree root> <new version>
'use strict';
const fs = require('node:fs');
const path = require('node:path');

const [pkgDir, root, newVersion] = process.argv.slice(2);
if (!pkgDir || !root || !newVersion) {
  console.error('usage: release_please_bump.cjs <release-please package dir> <tree root> <new version>');
  process.exit(2);
}
const src = path.join(pkgDir, 'build', 'src');
const { Version } = require(path.join(src, 'version'));
const { Generic } = require(path.join(src, 'updaters', 'generic'));
const { GenericJson } = require(path.join(src, 'updaters', 'generic-json'));
const { ReleasePleaseManifest } = require(path.join(src, 'updaters', 'release-please-manifest'));

const version = Version.parse(newVersion);
const config = JSON.parse(fs.readFileSync(path.join(root, 'release-please-config.json'), 'utf8'));
const extra = config.packages['.']['extra-files'];

function update(rel, updater) {
  const file = path.join(root, rel);
  const before = fs.readFileSync(file, 'utf8');
  const after = updater.updateContent(before);
  fs.writeFileSync(file, after);
  console.log(`${before === after ? 'unchanged' : 'updated'} ${rel}`);
}

for (const entry of extra) {
  if (typeof entry !== 'object') throw new Error(`string extra-file ${entry} is not supported by this test`);
  const rels = entry.glob ? fs.globSync(entry.path, { cwd: root }) : [entry.path];
  if (rels.length === 0) throw new Error(`extra-file ${entry.path} matches no file`);
  for (const rel of rels) {
    if (entry.type === 'generic') update(rel, new Generic({ version, versionsMap: new Map() }));
    else if (entry.type === 'json') update(rel, new GenericJson(entry.jsonpath, version));
    else throw new Error(`extra-file type ${entry.type} is not supported by this test`);
  }
}
update('.release-please-manifest.json', new ReleasePleaseManifest({
  version,
  versionsMap: new Map([['.', version]]),
}));
