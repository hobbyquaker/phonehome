// phonehome with a password instead of a provider, as it stands in a house: behind a proxy that speaks HTTPS, because the cookie of a session is only
// sent over that. The certificate is made for this run and nobody trusts it.  node login-server.mjs <directory> <port>
import { execFileSync, spawn } from 'node:child_process';
import { mkdirSync, readFileSync, writeFileSync } from 'node:fs';
import { request } from 'node:http';
import { createServer } from 'node:https';
import { join } from 'node:path';

const [dir, port] = [process.argv[2], Number(process.argv[3])];
mkdirSync(dir, { recursive: true });
const file = (name) => join(dir, name);
const program = join(import.meta.dirname, '..', 'bin', 'phonehome');
writeFileSync(file('password'), execFileSync(program, ['hash-password'], { input: 'correct horse battery\n' }), { mode: 0o600 });
writeFileSync(file('token'), 'login-test-token-that-is-no-secret-0123456789', { mode: 0o600 });
execFileSync('openssl', ['req', '-x509', '-newkey', 'ec', '-pkeyopt', 'ec_paramgen_curve:prime256v1', '-nodes', '-days', '2', '-subj', '/CN=localhost', '-keyout', file('key.pem'), '-out', file('cert.pem')], { stdio: 'ignore' });

const child = spawn(program, [], {
	stdio: ['ignore', 'inherit', 'inherit'],
	env: { ...process.env, PH_LISTEN: `127.0.0.1:${port + 1}`, PH_BASE_URL: `https://localhost:${port}`, PH_DATA_DIR: dir, PH_FEED_TOKEN_FILE: file('token'), PH_LOGIN_USER: 'me', PH_LOGIN_PASSWORD_FILE: file('password') }
});
createServer({ key: readFileSync(file('key.pem')), cert: readFileSync(file('cert.pem')) }, (req, res) => {
	// As a proxy does it: the address it sees comes last. A test says who it is with a header of its own.
	const from = req.headers['x-test-from'] ?? req.socket.remoteAddress;
	const to = request({ host: '127.0.0.1', port: port + 1, method: req.method, path: req.url, headers: { ...req.headers, 'x-forwarded-for': from } }, (r) => {
		res.writeHead(r.statusCode, r.headers);
		r.pipe(res);
	});
	to.on('error', () => res.writeHead(502).end());
	req.pipe(to);
}).listen(port, '127.0.0.1');
for (const s of ['SIGTERM', 'SIGINT']) process.on(s, () => (child.kill(), process.exit(0)));
child.on('exit', (code) => process.exit(code ?? 1));
