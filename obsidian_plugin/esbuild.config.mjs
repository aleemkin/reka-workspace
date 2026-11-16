import { context, build } from 'esbuild';
const origin = new URL(process.env.REKA_BASE_URL || 'https://reka.aleemk.in');
if (origin.protocol !== 'https:' || origin.pathname !== '/' || origin.username || origin.password || origin.search || origin.hash) throw new Error('REKA_BASE_URL must be an HTTPS origin.');
const options = {
  define: { REKA_BASE_URL: JSON.stringify(origin.origin) },
  entryPoints: ['src/main.ts'], bundle: true, external: ['obsidian'],
  format: 'cjs', target: 'es2022', platform: 'browser', outfile: 'main.js',
  logLevel: 'info', sourcemap: process.argv.includes('--watch') ? 'inline' : false,
};
if (process.argv.includes('--watch')) {
  await (await context(options)).watch();
} else {
  await build(options);
}
