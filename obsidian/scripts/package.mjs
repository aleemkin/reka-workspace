import { copyFile, mkdir, readFile, writeFile } from 'node:fs/promises';
import { execFileSync } from 'node:child_process';
import { createHash } from 'node:crypto';
await mkdir('dist/reka', { recursive: true });
for (const file of ['main.js', 'manifest.json', 'styles.css']) await copyFile(file, `dist/reka/${file}`);
execFileSync('python3', ['-c', `
from zipfile import ZipFile, ZIP_DEFLATED
from pathlib import Path
with ZipFile('dist/reka-obsidian.zip', 'w', compression=ZIP_DEFLATED) as archive:
    for name in ('main.js', 'manifest.json', 'styles.css'):
        archive.write(Path('dist/reka') / name, 'reka/' + name)
`]);
const hash = createHash('sha256').update(await readFile('dist/reka-obsidian.zip')).digest('hex');
await writeFile('dist/SHA256SUMS', `${hash}  reka-obsidian.zip\n`);
console.log('Installable plugin: dist/reka (copy this directory into your vault’s .obsidian/plugins/).');
console.log('Archive: dist/reka-obsidian.zip; checksum: dist/SHA256SUMS.');
