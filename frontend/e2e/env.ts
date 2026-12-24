// Port bisa diganti lewat environment variable untuk mesin yang 8080 atau
// 5173-nya sudah terpakai. CI memakai nilai bawaan.
export const BACKEND_PORT = Number(process.env.E2E_BACKEND_PORT ?? 8080);
export const WEB_PORT = Number(process.env.E2E_WEB_PORT ?? 5173);
export const BINARY = `e2e/.bin/exchange${process.platform === 'win32' ? '.exe' : ''}`;
