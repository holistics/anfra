#!/usr/bin/env node
// Stands in for the anfra binary in tests: `init`, `auth logout`, `status` and `serve`, for the folder it runs in. The files
// there say how it behaves: server.json is the running server, and `behaviour` holds one word.
import {
  appendFileSync, existsSync, mkdirSync, readFileSync, rmSync, writeFileSync,
} from 'node:fs';

const behaviour = existsSync('behaviour') ? readFileSync('behaviour', 'utf8').trim() : '';
const answer = () => {
  writeFileSync('server.json', JSON.stringify({ state: 'healthy', url: 'http://127.0.0.1:1234' }));
};

if (process.argv[2] === 'init') {
  if (behaviour === 'fails') {
    console.error(JSON.stringify({ error: { code: 'command_failed', message: "GitHub didn't answer." } }));
    process.exit(1);
  }
  mkdirSync('.anfra', { recursive: true });
  if (process.argv.includes('--example')) writeFileSync('sample', '');
  process.exit(0);
}

if (process.argv[2] === 'auth') {
  console.error(JSON.stringify({
    error: { code: 'command_failed', message: "Couldn't revoke the login.", details: { hints: ['Revoke it at https://bi.example.com.'] } },
  }));
  process.exit(1);
}

if (process.argv[2] === 'status') {
  const running = existsSync('server.json');
  console.log(JSON.stringify({ server: running ? JSON.parse(readFileSync('server.json', 'utf8')) : { state: 'not_running' } }));
  process.exit(running ? 0 : 1);
}

appendFileSync('starts', 'started\n');
console.error('fake anfra serve is starting');
if (behaviour === 'fails') {
  console.error('the port is taken');
  process.exit(3);
}
if (behaviour === 'loses the race') {
  answer(); // another server, which won
  process.exit(1);
}
process.on('SIGTERM', () => {
  rmSync('server.json', { force: true });
  appendFileSync('stops', 'stopped\n');
  process.exit(0);
});
if (behaviour !== 'never answers') setTimeout(answer, 50);
if (behaviour === 'crashes') setTimeout(() => { rmSync('server.json'); console.error('out of memory'); process.exit(2); }, 600);
setInterval(() => {}, 1000);
