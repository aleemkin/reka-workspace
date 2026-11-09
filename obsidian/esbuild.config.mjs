import { context, build } from 'esbuild';
import { baseOrigin } from './scripts/origin.mjs';
const origin = baseOrigin(process.env.REKA_BASE_URL || 'https://reka.aleemk.in', process.argv.includes('--watch'));
const options = {
  define: { REKA_BASE_URL: JSON.stringify(origin) },
  entryPoints: ['src/main.ts'], bundle: true, external: ['obsidian', 'electron', 'http', 'https'],
  loader: { '.webp': 'dataurl' },
  format: 'cjs', target: 'es2022', platform: 'browser', outfile: 'main.js',
  logLevel: 'info', sourcemap: process.argv.includes('--watch') ? 'inline' : false,
};
if (process.argv.includes('--watch')) {
  await (await context(options)).watch();
} else {
  await build(options);
}
