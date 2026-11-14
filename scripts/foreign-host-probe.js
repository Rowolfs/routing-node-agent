// Run inside remnawave-node: node foreign-host-probe.js < client-outbounds.json
// stdin contains credentials and must never be logged or written to disk.
// This tool mutates ONLY a temporary Xray instance, never the working core.
'use strict';
const fs = require('node:fs');
const os = require('node:os');
const path = require('node:path');
const net = require('node:net');
const http = require('node:http');
const http2 = require('node:http2');
const crypto = require('node:crypto');
const cp = require('node:child_process');
const binary = '/usr/local/bin/xray';
const pause = ms => new Promise(resolve => setTimeout(resolve, ms));
const emit = (event, details = {}) => console.log(JSON.stringify({ at: new Date().toISOString(), event, ...details }));
const check = (condition, message) => { if (!condition) throw new Error(message); };
const environment = key => fs.readFileSync('/run/s6/container_environment/' + key, 'utf8').trim();
const fingerprint = value => crypto.createHash('sha256').update(JSON.stringify(value)).digest('hex');
let child;
let directory;
let stage = 'input-validation';

function redact(text, input) {
  const values = [];
  const collect = value => {
    if (typeof value === 'string' && value.length >= 6) values.push(value);
    else if (value && typeof value === 'object') Object.values(value).forEach(collect);
  };
  collect(input);
  for (const value of values.sort((a, b) => b.length - a.length)) text = text.split(value).join('<redacted>');
  return text;
}

// Minimal read-only decoder for the official v26.6.27 observatory proto.
// This is a diagnostic tool, not the production agent's protobuf adapter.
function protobufFields(buffer) {
  let offset = 0;
  const fields = new Map();
  function varint() {
    let value = 0, factor = 1;
    for (let count = 0; count < 10 && offset < buffer.length; count++) {
      const byte = buffer[offset++]; value += (byte & 127) * factor;
      if (!(byte & 128)) return value;
      factor *= 128;
    }
    throw new Error('Invalid diagnostic protobuf');
  }
  while (offset < buffer.length) {
    const tag = varint(), field = Math.floor(tag / 8), wire = tag % 8;
    let value;
    if (wire === 0) value = varint();
    else if (wire === 2) { const length = varint(); check(offset + length <= buffer.length, 'Invalid protobuf size'); value = buffer.subarray(offset, offset + length); offset += length; }
    else if (wire === 1 || wire === 5) { offset += wire === 1 ? 8 : 4; continue; }
    else throw new Error('Unsupported diagnostic protobuf');
    if (!fields.has(field)) fields.set(field, []);
    fields.get(field).push(value);
  }
  return fields;
}
function observation(socketName) {
  return new Promise((resolve, reject) => {
    const session = http2.connect('http://localhost', { createConnection: () => net.connect({ path: '\0' + socketName }) });
    let finished = false;
    const finish = (error, value) => { if (finished) return; finished = true; session.destroy(); if (error) reject(new Error('Observation RPC unavailable')); else resolve(value); };
    session.on('error', () => finish(true));
    const request = session.request({ ':method': 'POST', ':path': '/xray.core.app.observatory.command.ObservatoryService/GetOutboundStatus', 'content-type': 'application/grpc', te: 'trailers' });
    let data = Buffer.alloc(0), grpcStatus;
    request.setTimeout(5000, () => finish(true));
    request.on('error', () => finish(true));
    request.on('response', headers => { if (headers['grpc-status'] !== undefined) grpcStatus = String(headers['grpc-status']); });
    request.on('trailers', headers => { if (headers['grpc-status'] !== undefined) grpcStatus = String(headers['grpc-status']); });
    request.on('data', chunk => { data = Buffer.concat([data, chunk]); if (data.length > 1024 * 1024) finish(true); });
    request.on('end', () => {
      try {
        check(grpcStatus === '0' && data.length >= 5 && data[0] === 0, 'Observation response failed');
        const message = protobufFields(data.subarray(5, 5 + data.readUInt32BE(1)));
        const statuses = protobufFields(message.get(1)?.[0] || Buffer.alloc(0)).get(1) || [];
        finish(false, statuses.map(bytes => {
          const fields = protobufFields(bytes);
          return { tag: fields.get(4)?.[0]?.toString() || '', alive: fields.get(1)?.[0] === 1,
            last_try: fields.get(6)?.[0] || 0, error: fields.get(3)?.[0]?.toString() || '' };
        }));
      } catch { finish(true); }
    });
    request.end(Buffer.alloc(5));
  });
}

function api(target, command, args = [], input) {
  const result = cp.spawnSync(binary, ['api', command, '--server=' + target, '--timeout=2', '--json', ...args], {
    input, encoding: 'utf8', timeout: 5000, maxBuffer: 32 * 1024 * 1024,
  });
  if (result.status !== 0 && command === 'ado' && input) {
    let diagnostic = result.stderr || result.stdout || 'RPC failed';
    // Parser diagnostics may include supplied values. Remove every substantial
    // string from the client config before returning even a truncated error.
    const values = [];
    const collect = value => {
      if (typeof value === 'string' && value.length >= 6) values.push(value);
      else if (value && typeof value === 'object') Object.values(value).forEach(collect);
    };
    try { collect(JSON.parse(input)); } catch { diagnostic = 'Input could not be parsed'; }
    for (const value of values.sort((a, b) => b.length - a.length)) diagnostic = diagnostic.split(value).join('<redacted>');
    emit('outbound_build_failed', { diagnostic: diagnostic.slice(-1200) });
  }
  check(result.status === 0, 'Xray RPC ' + command + ' failed');
  // Mutating CLI commands emit a separate {} response per outbound, mixed
  // with progress lines. Their exit status is checked; inventory is verified
  // separately. Only read commands return one JSON document.
  if (command === 'ado' || command === 'rmo') return {};
  try { return JSON.parse(result.stdout.slice(result.stdout.indexOf('{'))); }
  catch { throw new Error('Invalid RPC response'); }
}
function tags(target) { return (api(target, 'lso').outbounds || []).map(o => o.tag).sort(); }
function selected(target, tag) { return (api(target, 'bi', [tag]).balancer?.principleTarget?.tag || []).filter(Boolean); }
function liveProcess() {
  return fs.readdirSync('/proc').filter(name => /^\d+$/.test(name)).flatMap(pid => {
    try {
      if (fs.readFileSync('/proc/' + pid + '/comm', 'utf8').trim() !== 'rw-core') return [];
      const stat = fs.readFileSync('/proc/' + pid + '/stat', 'utf8');
      return [{ pid, start: stat.slice(stat.lastIndexOf(')') + 2).split(' ')[19] }];
    } catch { return []; }
  });
}
async function liveConfig() {
  return new Promise((resolve, reject) => {
    const request = http.get({ socketPath: '\0' + environment('INTERNAL_SOCKET_PATH'),
      path: '/internal/get-config?token=' + encodeURIComponent(environment('INTERNAL_REST_TOKEN')) }, response => {
      let data = ''; let size = 0;
      response.on('data', chunk => { size += chunk.length; if (size > 32 * 1024 * 1024) request.destroy(); else data += chunk; });
      response.on('end', () => { try { check(response.statusCode === 200, 'Config HTTP failed'); resolve(JSON.parse(data)); } catch { reject(new Error('Invalid base config')); } });
      response.on('error', () => reject(new Error('Config response interrupted')));
    });
    request.setTimeout(5000, () => request.destroy());
    request.on('error', () => reject(new Error('Config socket unavailable')));
  });
}
async function reservePort() {
  const listener = net.createServer();
  await new Promise((resolve, reject) => { listener.once('error', reject); listener.listen(0, '127.0.0.1', resolve); });
  const port = listener.address().port;
  await new Promise(resolve => listener.close(resolve));
  return port;
}

// Explicit SOCKS5 CONNECT ensures the HTTP request uses the temporary Xray
// inbound and its balancer; there is no direct HTTP fallback in this client.
function socksHTTP(port) {
  return new Promise((resolve, reject) => {
    const socket = net.connect(port, '127.0.0.1');
    let stage = 0, buffer = Buffer.alloc(0), done = false;
    function finish(error, status) {
      if (done) return; done = true; socket.destroy();
      if (error) reject(new Error(error)); else resolve(status);
    }
    socket.setTimeout(10000, () => finish('SOCKS HTTP timeout'));
    socket.on('error', () => finish('SOCKS connection failed'));
    socket.on('end', () => finish('SOCKS connection ended before HTTP response'));
    socket.on('connect', () => socket.write(Buffer.from([5, 1, 0])));
    socket.on('data', chunk => {
      buffer = Buffer.concat([buffer, chunk]);
      if (buffer.length > 65536) { finish('HTTP response headers exceed limit'); return; }
      if (stage === 0) {
        if (buffer.length < 2) return;
        if (buffer[0] !== 5 || buffer[1] !== 0) { finish('SOCKS greeting rejected'); return; }
        buffer = buffer.subarray(2); stage = 1;
        const host = Buffer.from('www.gstatic.com');
        socket.write(Buffer.concat([Buffer.from([5, 1, 0, 3, host.length]), host, Buffer.from([0, 80])]));
      }
      if (stage === 1) {
        if (buffer.length < 5) return;
        if (buffer[0] !== 5 || buffer[1] !== 0) { finish('SOCKS destination rejected'); return; }
        const length = buffer[3] === 1 ? 10 : buffer[3] === 4 ? 22 : buffer[3] === 3 ? 7 + buffer[4] : 0;
        if (!length) { finish('Invalid SOCKS reply'); return; }
        if (buffer.length < length) return;
        buffer = buffer.subarray(length); stage = 2;
        socket.write('GET /generate_204 HTTP/1.1\r\nHost: www.gstatic.com\r\nConnection: close\r\n\r\n');
      }
      if (stage === 2 && buffer.includes('\r\n')) {
        const match = /^HTTP\/1\.[01] (\d{3})\b/.exec(buffer.toString('latin1'));
        if (!match) finish('Invalid HTTP status'); else finish(null, Number(match[1]));
      }
    });
  });
}

async function main() {
  const input = JSON.parse(fs.readFileSync(0, 'utf8'));
  check(Array.isArray(input.candidates) && input.candidates.length > 0 && input.candidates.length <= 5, 'Expected 1..5 candidates');
  for (const item of input.candidates) {
    check(typeof item.label === 'string' && item.label.length < 100, 'Invalid candidate label');
    check(item.outbound?.protocol === 'vless', 'Only VLESS candidates are supported');
    check(item.outbound.settings?.vnext?.[0]?.users?.[0]?.id, 'Missing Bridge User');
  }
  stage = 'read-live-baseline';
  const base = await liveConfig();
  const liveTarget = 'unix-abstract:' + environment('XTLS_API_SOCKET_PATH');
  const before = { config: fingerprint(base), process: fingerprint(liveProcess()), tags: fingerprint(tags(liveTarget)) };
  const id = crypto.randomBytes(8).toString('hex');
  const socketName = 'byr-foreign-' + id;
  const target = 'unix-abstract:' + socketName;
  const apiInbound = structuredClone(base.inbounds.find(i => i.tag === 'REMNAWAVE_API_INBOUND'));
  check(apiInbound, 'Missing API inbound template');
  apiInbound.tag = 'BRIDGE_API_IN'; apiInbound.listen = '@' + socketName;
  directory = fs.mkdtempSync(path.join(os.tmpdir(), 'backyard-foreign-probe-'));
  const candidates = [];
  const usedPorts = new Set();
  for (let index = 0; index < input.candidates.length; index++) {
    let port; do { port = await reservePort(); } while (usedPorts.has(port)); usedPorts.add(port);
    const item = input.candidates[index];
    const outbound = structuredClone(item.outbound); outbound.tag = 'BRIDGE_TEST_' + index;
    candidates.push({ label: item.label, outbound, port, balancer: 'BRIDGE_BALANCER_' + index, inbound: 'BRIDGE_SOCKS_' + index });
  }
  // This on-disk config has NO client credentials; outbounds are added by RPC stdin.
  const config = {
    log: { loglevel: 'none' }, stats: {}, api: { tag: 'BRIDGE_API', services: ['HandlerService', 'StatsService', 'RoutingService', 'ObservatoryService'] },
    inbounds: [apiInbound, ...candidates.map(c => ({ tag: c.inbound, listen: '127.0.0.1', port: c.port, protocol: 'socks', settings: { auth: 'noauth', udp: false } }))],
    outbounds: [{ tag: 'BASE_BLOCK', protocol: 'blackhole' }],
    routing: { rules: [{ inboundTag: [apiInbound.tag], outboundTag: 'BRIDGE_API' }, ...candidates.map(c => ({ inboundTag: [c.inbound], balancerTag: c.balancer }))],
      balancers: candidates.map(c => ({ tag: c.balancer, selector: [c.outbound.tag], strategy: { type: 'leastPing' } })) },
    observatory: { subjectSelector: ['BRIDGE_TEST_'], probeURL: 'http://www.gstatic.com/generate_204', probeInterval: '3s', enableConcurrency: true },
  };
  const filename = path.join(directory, 'config.json');
  fs.writeFileSync(filename, JSON.stringify(config), { mode: 0o600 });
  const results = [];
  try {
    stage = 'isolated-startup';
    // At startup the fixture contains only local API/SOCKS addresses, without
    // the supplied client outbounds or credentials. Capture only this phase.
    let startupOutput = '';
    child = cp.spawn(binary, ['run', '-config', filename], { stdio: ['ignore', 'pipe', 'pipe'] }); child.on('error', () => {});
    const capture = chunk => { if (stage === 'isolated-startup') startupOutput = (startupOutput + chunk).slice(-2048); };
    child.stdout.on('data', capture); child.stderr.on('data', capture);
    const readyDeadline = Date.now() + 10000; let ready = false;
    while (Date.now() < readyDeadline && !ready) { try { api(target, 'statssys'); ready = true; } catch { await pause(250); } }
    if (!ready) emit('isolated_startup_failed', { diagnostic: startupOutput.trim() });
    check(ready, 'Isolated core did not start');
    const initialTags = fingerprint(tags(target));
    stage = 'add-client-outbounds';
    api(target, 'ado', ['stdin:'], JSON.stringify({ outbounds: candidates.map(c => c.outbound) }));
    const addedTags = tags(target);
    check(candidates.every(c => addedTags.includes(c.outbound.tag)), 'Some temporary outbounds were not added');
    emit('foreign_test_started', { candidates: candidates.map(c => c.label), live_core_mutated: false });
    stage = 'observe-foreign-hosts';
    const deadline = Date.now() + 25000;
    const healthy = new Set();
    while (Date.now() < deadline && healthy.size < candidates.length) {
      for (const c of candidates) if (selected(target, c.balancer).includes(c.outbound.tag)) healthy.add(c.label);
      if (healthy.size < candidates.length) await pause(500);
    }
    const statuses = await observation(socketName);
    for (const c of candidates) {
      stage = 'socks-http-request';
      const result = { host: c.label, observatory_healthy: healthy.has(c.label), http_status: null };
      const status = statuses.find(s => s.tag === c.outbound.tag);
      result.probe_attempted = Boolean(status?.last_try);
      if (status?.error) result.probe_error = redact(status.error, input).slice(0, 900);
      if (result.observatory_healthy) {
        try { result.http_status = await socksHTTP(c.port); }
        catch (error) { result.error = error.message; }
      }
      results.push(result); emit('foreign_host_result', result);
    }
    stage = 'remove-temporary-outbounds';
    for (const c of candidates) api(target, 'rmo', [c.outbound.tag]);
    check(fingerprint(tags(target)) === initialTags, 'Temporary inventory not restored');
    check(candidates.every(c => selected(target, c.balancer).length === 0), 'Removed temporary outbound still selected');
    emit('temporary_outbounds_removed', { inventory_restored: true });
  } finally {
    if (child && child.exitCode === null) {
      const exit = new Promise(resolve => child.once('exit', resolve)); child.kill('SIGTERM');
      await Promise.race([exit, pause(3000)]);
      if (child.exitCode === null) { child.kill('SIGKILL'); await exit; }
    }
    child = undefined;
    fs.rmSync(directory, { recursive: true, force: true }); directory = undefined;
    const unchanged = { base_config_unchanged: fingerprint(await liveConfig()) === before.config,
      live_process_unchanged: fingerprint(liveProcess()) === before.process, live_inventory_unchanged: fingerprint(tags(liveTarget)) === before.tags };
    emit('final_verification', unchanged);
    check(Object.values(unchanged).every(Boolean), 'Working core baseline changed during test');
  }
  stage = 'verify-http-success';
  check(results.some(r => r.http_status === 204), 'No Foreign Host completed HTTP 204 through the supplied Bridge User');
}
for (const signal of ['SIGINT', 'SIGTERM']) process.on(signal, () => {
  if (child) child.kill('SIGKILL');
  if (directory) fs.rmSync(directory, { recursive: true, force: true });
  process.exit(130);
});
main().catch(() => { emit('failed', { stage, error: 'Foreign Host probe did not complete successfully; see sanitized result events' }); process.exitCode = 1; });
