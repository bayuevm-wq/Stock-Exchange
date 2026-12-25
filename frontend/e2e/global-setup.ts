import { execSync, spawn } from 'node:child_process';
import { connect } from 'node:net';
import { BACKEND_PORT, BINARY, WEB_PORT } from './env';

function inUse(port: number, host: string) {
  return new Promise<boolean>(resolve => {
    const socket = connect({ port, host });
    socket.setTimeout(1000, () => { socket.destroy(); resolve(false); });
    socket.once('connect', () => { socket.destroy(); resolve(true); });
    socket.once('error', () => resolve(false));
  });
}

async function requireFree(port: number, variable: string) {
  if ((await inUse(port, '127.0.0.1')) || (await inUse(port, '::1'))) {
    throw new Error(
      `Port ${port} sudah dipakai program lain. Matikan program itu, atau pilih port lain lewat ${variable}.`,
    );
  }
}

// Membangun backend dan web, lalu menyajikan hasil build lewat vite preview.
// Backend dijalankan oleh tiap tes supaya bisa dimatikan dan dinyalakan lagi.
export default async function globalSetup() {
  await requireFree(BACKEND_PORT, 'E2E_BACKEND_PORT');
  await requireFree(WEB_PORT, 'E2E_WEB_PORT');

  execSync(`go build -o frontend/${BINARY} ./cmd/exchange`, { cwd: '..', stdio: 'inherit' });
  execSync('npm run build', { stdio: 'inherit' });

  // Database sementara untuk seluruh sesi tes, dihapus sesudahnya. Database
  // aplikasi tidak pernah dipakai.
  if (!process.env.TEST_DATABASE_URL) throw new Error('Tes E2E butuh TEST_DATABASE_URL');
  const database = execSync('go run ./internal/testdb/cmd create', { cwd: '..', encoding: 'utf8' }).trim();
  process.env.E2E_DATABASE_URL = database;
  const dropDatabase = () => execSync('go run ./internal/testdb/cmd drop',
    { cwd: '..', stdio: 'inherit', env: { ...process.env, DATABASE_URL: database } });

  const preview = spawn(
    process.execPath,
    ['node_modules/vite/bin/vite.js', 'preview', '--host', 'localhost', '--port', String(WEB_PORT), '--strictPort'],
    { env: { ...process.env, BACKEND_URL: `http://127.0.0.1:${BACKEND_PORT}` }, stdio: 'ignore' },
  );
  for (let i = 0; i < 100; i++) {
    if ((await inUse(WEB_PORT, '127.0.0.1')) || (await inUse(WEB_PORT, '::1'))) {
      return () => { preview.kill(); dropDatabase(); };
    }
    await new Promise(r => setTimeout(r, 100));
  }
  preview.kill();
  dropDatabase();
  throw new Error(`vite preview tidak menyala di port ${WEB_PORT}`);
}
