import { spawn } from 'node:child_process';
import { createInterface } from 'node:readline';

const commands = [
    { name: 'server', color: '\x1b[34m' },
    { name: 'queue', color: '\x1b[32m' },
    { name: 'vite', color: '\x1b[35m' },
];
const reset = '\x1b[0m';
const npm = process.platform === 'win32' ? 'npm.cmd' : 'npm';
const children = new Map();
let shuttingDown = false;
let exitCode = 0;
let remaining = commands.length;

function prefixLines(name, color, stream) {
    const lines = createInterface({ input: stream });
    lines.on('line', (line) => {
        process.stdout.write(`${color}[${name}]${reset} ${line}\n`);
    });
}

function shutdown(code) {
    if (shuttingDown) {
        return;
    }
    shuttingDown = true;
    exitCode = code;
    process.exitCode = code;
    for (const child of children.values()) {
        if (child.exitCode === null && child.signalCode === null) {
            child.kill('SIGTERM');
        }
    }
    setTimeout(() => {
        for (const child of children.values()) {
            if (child.exitCode === null && child.signalCode === null) {
                child.kill('SIGKILL');
            }
        }
        process.exit(exitCode);
    }, 5000).unref();
}

for (const { name, color } of commands) {
    const child = spawn(npm, ['run', `dev:${name}`], { stdio: ['ignore', 'pipe', 'pipe'] });
    children.set(name, child);
    prefixLines(name, color, child.stdout);
    prefixLines(name, color, child.stderr);
    child.on('error', (error) => {
        process.stderr.write(`${color}[${name}]${reset} ${error.message}\n`);
        shutdown(1);
    });
    child.on('exit', (code, signal) => {
        remaining--;
        if (!shuttingDown) {
            shutdown(code ?? (signal ? 1 : 0));
        }
        if (remaining === 0) {
            process.exit(exitCode);
        }
    });
}

process.on('SIGINT', () => shutdown(130));
process.on('SIGTERM', () => shutdown(143));
