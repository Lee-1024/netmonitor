import {randomBytes} from 'node:crypto';
import {mkdirSync,writeFileSync} from 'node:fs';

const dir = new URL('../secrets/dev/', import.meta.url);
mkdirSync(dir, {recursive:true, mode:0o700});
const token = () => randomBytes(32).toString('hex');
try {
  writeFileSync(new URL('credentials.json',dir),
    JSON.stringify({admin_token:token(),agents:{local:token()}},null,2),
    {flag:'wx',mode:0o600});
} catch (error) {
  if (error.code !== 'EEXIST') throw error;
}
console.log('开发凭据位于 secrets/dev/credentials.json，已有文件保持不变。');
