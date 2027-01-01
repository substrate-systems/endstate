// Makes catalog/app-descriptions.json: one short line for each app of the public catalogues of Winget and Homebrew, and
// the name of each cask of Homebrew.
//
//   node scripts/app-descriptions.mjs --winget-pkgs FOLDER --brew-formulae FILE --brew-casks FILE --out FILE
//
// FOLDER is a checkout of https://github.com/microsoft/winget-pkgs (MIT). Each package folder has one folder for each
// version, and the line comes from the newest one. The two FILEs are formula.json and cask.json from
// https://formulae.brew.sh/api (BSD-2-Clause). Endstate shows a line as the words of the package, never as its own.
//
// The release makes the full file. The one in the repository has only the apps that the catalogue of Endstate names,
// and stands in when a public catalogue does not answer.
import { readdirSync, readFileSync, writeFileSync } from 'node:fs';
import { join } from 'node:path';
import { parseArgs } from 'node:util';

const names = ['winget-pkgs', 'brew-formulae', 'brew-casks', 'out'];
const { values: options } = parseArgs({ options: Object.fromEntries(names.map((name) => [name, { type: 'string' }])) });
if (names.some((name) => !options[name])) {
  console.error('usage: app-descriptions.mjs --winget-pkgs FOLDER --brew-formulae FILE --brew-casks FILE --out FILE');
  process.exit(2);
}

const LONGEST = 110;
const compareVersions = (a, b) => a.localeCompare(b, 'en', { numeric: true });

// The manifests have one key on each line at this depth. A value can stand in quotation marks, or go on in the next lines.
function field(text, name) {
  const lines = text.split(/\r?\n/);
  const at = lines.findIndex((line) => line.startsWith(`${name}:`));
  if (at < 0) return '';
  let value = lines[at].slice(name.length + 1).trim();
  if (/^[|>][-+]?$/.test(value)) value = '';
  for (let i = at + 1; i < lines.length && /^\s+\S/.test(lines[i]); i++) value += ` ${lines[i].trim()}`;
  value = value.trim();
  if (value.startsWith('"') && value.endsWith('"')) {
    // YAML has more escapes than JSON.
    const plain = value.replace(/\\(?:U([0-9a-fA-F]{8})|x([0-9a-fA-F]{2})|(["\\/bfnrtu])|(.))/g, (all, long, short, json) => {
      if (json) return all;
      const code = parseInt(long ?? short ?? '20', 16);
      return JSON.stringify(code > 0x10ffff ? ' ' : String.fromCodePoint(code)).slice(1, -1);
    });
    try { return JSON.parse(plain); } catch { return plain.slice(1, -1); }
  }
  return value.startsWith("'") && value.endsWith("'") ? value.slice(1, -1).replaceAll("''", "'") : value;
}

// One plain line. Text with a link, or mostly in another script than English, is not what a person needs here.
export function oneLine(text) {
  let line = text.replace(/[\p{Cc}\p{Cf}\p{Extended_Pictographic}\uFE0F]/gu, ' ').replace(/\s+/g, ' ').trim();
  if (/https?:|www\./i.test(line)) return '';
  const all = line.match(/\p{L}/gu) ?? [];
  if (all.filter((letter) => !/\p{Script=Latin}/u.test(letter)).length * 2 > all.length) return '';
  if (line.length > LONGEST) line = /^(.{20,}?[.!?])\s/.exec(line)?.[1] ?? line;
  if (line.length > LONGEST) line = `${line.slice(0, LONGEST - 1).replace(/[\s,;:.–-]*\S*$/, '')}…`;
  return line.replace(/(?<!\.)\.$/, '').trim();
}

const letters = (text) => text.toLowerCase().replace(/[^\p{L}\p{N}]/gu, '');

// A line that is only "none" or the name of the app again says nothing. The ID has the name in its last parts.
export function saysNothing(id, line) {
  const parts = id.split('.');
  const said = letters(line);
  return ['', 'none', 'na', 'null', 'tbd', 'todo', 'nodescription'].includes(said) || parts.some((_, i) => letters(parts.slice(i).join('')) === said);
}

const found = {};
let packages = 0;
let withoutEnglish = 0;
function walk(folder, id) {
  const entries = readdirSync(folder, { withFileTypes: true });
  const versions = [];
  for (const entry of entries) {
    if (!entry.isDirectory()) continue;
    const inside = join(folder, entry.name);
    if (id.length > 1 && readdirSync(inside).includes(`${id.join('.')}.yaml`)) versions.push(entry.name);
    else walk(inside, [...id, entry.name]);
  }
  if (!versions.length) return;
  packages++;
  const newest = join(folder, versions.sort(compareVersions).at(-1));
  const files = readdirSync(newest);
  const english = files.find((file) => file.endsWith('.locale.en-US.yaml')) ?? files.find((file) => /\.locale\.en(-\w+)?\.yaml$/.test(file));
  if (!english) return void withoutEnglish++;
  const line = oneLine(field(readFileSync(join(newest, english), 'utf8'), 'ShortDescription'));
  if (line && !saysNothing(id.join('.'), line)) found[id.join('.')] = line;
}
for (const letter of readdirSync(join(options['winget-pkgs'], 'manifests'))) walk(join(options['winget-pkgs'], 'manifests', letter), []);

// A cask is an app and a formula a program for the terminal. Both can have the same name.
const brew = {};
const caskNames = {}; // by the token, which is all that Homebrew lists on a computer
for (const [file, refOf] of [['brew-formulae', (entry) => entry.name], ['brew-casks', (entry) => `cask:${entry.token}`]]) {
  for (const entry of JSON.parse(readFileSync(options[file], 'utf8'))) {
    const line = oneLine(entry.desc ?? '');
    if (line && !saysNothing(entry.token ?? entry.name, line)) brew[refOf(entry)] = line;
    const name = entry.token && [entry.name].flat()[0]?.replace(/[\p{Cc}\p{Cf}\s]+/gu, ' ').trim();
    if (name) caskNames[entry.token] = name;
  }
}

// A catalogue that lost most of its lines has a new form. The release then keeps the file of the repository.
for (const [name, lines, least] of [['winget', found, 10000], ['brew', brew, 10000]]) {
  if (Object.keys(lines).length < least) throw new Error(`only ${Object.keys(lines).length} descriptions from ${name}`);
}

// A release without the names is still a good one, so it only says that they are missing.
if (Object.keys(caskNames).length < 5000) console.log(`::warning::Only ${Object.keys(caskNames).length} casks have a name.`);

// The release workflow counts the descriptions by the four spaces before them, so the names have six.
const block = (lines, indent = '    ') => Object.keys(lines).sort().map((id) => `${indent}${JSON.stringify(id)}: ${JSON.stringify(lines[id])}`).join(',\n');
writeFileSync(options.out, `{
  "version": 1,
  "source": "https://github.com/microsoft/winget-pkgs and https://formulae.brew.sh",
  "licence": "MIT and BSD-2-Clause, see app-descriptions.LICENSE.txt",
  "winget": {
${block(found)}
  },
  "brew": {
${block(brew)}
  },
  "caskNames": {
${block(caskNames, '      ')}
  }
}
`);
console.log(`${packages} packages, ${Object.keys(found).length} with a line, ${withoutEnglish} without English; ${Object.keys(brew).length} from Homebrew, ${Object.keys(caskNames).length} names of casks`);
