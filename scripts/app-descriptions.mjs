// Makes catalog/app-descriptions.json: one short line for each app of the public Winget catalogue.
//
//   node scripts/app-descriptions.mjs --winget-pkgs FOLDER --out FILE
//
// FOLDER is a checkout of https://github.com/microsoft/winget-pkgs (MIT). Each package folder has one folder for each
// version, and the line comes from the newest one. Endstate shows it as the words of the package, never as its own.
import { readdirSync, readFileSync, writeFileSync } from 'node:fs';
import { join } from 'node:path';
import { parseArgs } from 'node:util';

const { values: options } = parseArgs({ options: { 'winget-pkgs': { type: 'string' }, out: { type: 'string' } } });
if (!options['winget-pkgs'] || !options.out) {
  console.error('usage: app-descriptions.mjs --winget-pkgs FOLDER --out FILE');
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
    try { return JSON.parse(value); } catch { return value.slice(1, -1); }
  }
  return value.startsWith("'") && value.endsWith("'") ? value.slice(1, -1).replaceAll("''", "'") : value;
}

// One plain line. Text with a link or a control character is not what a person needs here.
export function oneLine(text) {
  let line = text.replace(/[\p{Cc}\p{Cf}\p{Extended_Pictographic}\uFE0F]/gu, ' ').replace(/\s+/g, ' ').trim();
  if (/https?:|www\./i.test(line)) return '';
  if (line.length > LONGEST) line = /^(.{20,}?[.!?])\s/.exec(line)?.[1] ?? line;
  if (line.length > LONGEST) line = `${line.slice(0, LONGEST - 1).replace(/[\s,;:.–-]*\S*$/, '')}…`;
  return line.replace(/(?<!\.)\.$/, '');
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

const lines = Object.keys(found).sort().map((id) => `    ${JSON.stringify(id)}: ${JSON.stringify(found[id])}`);
writeFileSync(options.out, `{
  "version": 1,
  "source": "https://github.com/microsoft/winget-pkgs",
  "licence": "MIT, see app-descriptions.LICENSE.txt",
  "winget": {
${lines.join(',\n')}
  }
}
`);
console.log(`${packages} packages, ${Object.keys(found).length} with a line, ${withoutEnglish} without English`);
