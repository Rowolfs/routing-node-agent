// Run INSIDE the Remnawave Node 2.8.0 container. Node.js built-ins only.
// Default is read-only. --apply enables the explicitly reversible experiment.
// Full configs and RPC response bodies must never be printed: they contain credentials.
'use strict';
const fs = require('node:fs');
const os = require('node:os');
const path = require('node:path');
const net = require('node:net');
const http = require('node:http');
const crypto = require('node:crypto');
const cp = require('node:child_process');

const binary = '/usr/local/bin/xray';
const pause = ms => new Promise(resolve => setTimeout(resolve, ms));
const emit = (event, details = {}) => process.stdout.write(JSON.stringify({ at: new Date().toISOString(), event, ...details }) + '\n');
const check = (condition, message) => { if (!condition) throw new Error(message); };
const environment = name => fs.readFileSync('/run/s6/container_environment/' + name, 'utf8').trim();
const target = 'unix-abstract:' + environment('XTLS_API_SOCKET_PATH');
const id = crypto.randomBytes(8).toString('hex');
const probeTag = 'FOREIGN-BYR-PROBE-' + id;

function invoke(server, command, args = [], input) {
  const result = cp.spawnSync(binary, ['api', command, '--server=' + server, '--timeout=3', '--json', ...args], {
    input, encoding: 'utf8', timeout: 7000, maxBuffer: 32 * 1024 * 1024,
  });
  // Do not propagate CLI stderr: parser/build errors may contain connection parameters.
  check(result.status === 0, 'Xray RPC command ' + command + ' failed');
  const start = result.stdout.indexOf('{');
  check(start !== -1, 'Xray RPC command ' + command + ' returned no JSON');
  try { return JSON.parse(result.stdout.slice(start)); }
  catch { throw new Error('Xray RPC command ' + command + ' returned invalid JSON'); }
}
function tags(server) {
  return (invoke(server, 'lso').outbounds || []).map(outbound => outbound.tag).sort();
}
function selected(server, balancer) {
  return (invoke(server, 'bi', [balancer]).balancer?.principleTarget?.tag || []).filter(Boolean);
}
function hash(value) { return crypto.createHash('sha256').update(JSON.stringify(value)).digest('hex'); }
function coreProcesses() {
  const result = [];
  for (const entry of fs.readdirSync('/proc').filter(name => /^\d+$/.test(name))) {
    try {
      if (fs.readFileSync('/proc/' + entry + '/comm', 'utf8').trim() === 'rw-core') {
        const stat = fs.readFileSync('/proc/' + entry + '/stat', 'utf8');
        result.push({ pid: Number(entry), start_ticks: stat.slice(stat.lastIndexOf(')') + 2).split(' ')[19] });
      }
    } catch { /* Process may have exited while enumerating. */ }
  }
  return result.sort((a, b) => a.pid - b.pid);
}
async function config() {
  return new Promise((resolve, reject) => {
    const request = http.get({ socketPath: '\0' + environment('INTERNAL_SOCKET_PATH'),
      path: '/internal/get-config?token=' + encodeURIComponent(environment('INTERNAL_REST_TOKEN')) }, response => {
      const buffers = []; let size = 0;
      response.on('data', chunk => {
        size += chunk.length;
        if (size > 32 * 1024 * 1024) { request.destroy(); reject(new Error('Base config exceeds size limit')); }
        else buffers.push(chunk);
      });
      response.on('end', () => {
        try { check(response.statusCode === 200, 'Config HTTP failed'); resolve(JSON.parse(Buffer.concat(buffers))); }
        catch { reject(new Error('Invalid base config response')); }
      });
      response.on('error', () => reject(new Error('Config response interrupted')));
    });
    request.setTimeout(5000, () => request.destroy());
    request.on('error', () => reject(new Error('Config socket unavailable')));
  });
}
async function listen(server) {
  await new Promise((resolve, reject) => { server.once('error', reject); server.listen(0, '127.0.0.1', resolve); });
  return server.address().port;
}
async function until(predicate, timeoutMs) {
  const deadline = Date.now() + timeoutMs;
  while (Date.now() < deadline) {
    if (predicate()) return true;
    await pause(500);
  }
  return false;
}

async function liveCanary(base, baseline) {
  const source = base.outbounds.find(outbound => outbound.tag === 'FOREIGN');
  check(source?.protocol === 'vless', 'Canary requires the existing VLESS FOREIGN outbound');
  check(source.streamSettings?.network === 'tcp' && source.streamSettings?.security === 'reality', 'Canary supports the inspected TCP Reality fixture only');
  check(!source.proxySettings && !source.streamSettings?.sockopt?.dialerProxy, 'Canary cannot use an indirect dialer');
  check(source.settings?.vnext?.length === 1, 'Canary requires exactly one VLESS server');
  const balancers = base.routing.balancers;
  const matches = balancers.filter(balancer => balancer.selector.some(prefix => probeTag.startsWith(prefix)));
  check(matches.length === 1 && matches[0].tag === 'FOREIGN_BALANCER' && matches[0].strategy?.type === 'leastPing', 'Canary would affect an unexpected balancer');
  check(!invoke(target, 'bi', ['FOREIGN_BALANCER']).balancer?.override?.target, 'Canary requires an unoverridden balancer');
  check(base.observatory?.enableConcurrency === true && base.observatory?.probeInterval === '30s', 'Unexpected observatory timing');
  check(base.observatory.subjectSelector.some(prefix => probeTag.startsWith(prefix)), 'Observatory would not select canary');
  check(!baseline.includes(probeTag), 'Probe tag already exists');

  let attempts = 0;
  const attemptTimes = [];
  // Never return a valid Reality handshake or HTTP response. The canary cannot
  // become Alive and therefore cannot be picked by the existing leastPing.
  const receiver = net.createServer(socket => { attempts++; attemptTimes.push(Date.now()); socket.destroy(); });
  const port = await listen(receiver);
  const outbound = structuredClone(source);
  outbound.tag = probeTag;
  outbound.settings.vnext[0].address = '127.0.0.1';
  outbound.settings.vnext[0].port = port;
  let addAttempted = false;
  let watchdog;
  let removed = false;
  try {
    // Independent cleanup survives this process being killed. Uses only our
    // random tag, never a static tag. No secrets are passed on command line.
    watchdog = cp.spawn(process.execPath, ['-e', `
      const fs=require('fs'),cp=require('child_process');
      setTimeout(()=>{
        const s=fs.readFileSync('/run/s6/container_environment/XTLS_API_SOCKET_PATH','utf8').trim();
        cp.spawnSync('/usr/local/bin/xray',['api','rmo','--server=unix-abstract:'+s,'--timeout=5',process.argv[1]],{stdio:'ignore',timeout:10000});
      },180000);
    `, probeTag], { detached: true, stdio: 'ignore' });
    watchdog.unref();
    addAttempted = true;
    invoke(target, 'ado', ['stdin:'], JSON.stringify({ outbounds: [outbound] }));
    check(tags(target).includes(probeTag), 'Added canary absent from runtime inventory');
    emit('live_added', { tag: probeTag, selected_by: matches.map(b => b.tag), canary: 'rejects all connections' });
    const observed = await until(() => attempts > 0, 45000);
    check(observed, 'Existing observatory did not connect to canary within 45 seconds');
    const chosen = selected(target, 'FOREIGN_BALANCER');
    check(!chosen.includes(probeTag), 'Rejecting canary unexpectedly selected');
    emit('live_observatory_detected', { connection_attempts: attempts, balancer_target: chosen });
    invoke(target, 'rmo', [probeTag]);
    removed = true;
    check(hash(tags(target)) === hash(baseline), 'Runtime inventory not restored after RemoveOutbound');
    const removedAt = Date.now();
    emit('live_removed', { runtime_inventory_restored: true, checking_next_observer_cycle: true });
    // RemoveOutbound does not cancel a probe already holding a handler. Xray's
    // HTTP probe timeout is 5 seconds; allow it to settle before measuring the
    // next 30-second discovery cycle. Late retries are evidence, not new cycles.
    await pause(6000);
    const attemptsAfterRemoval = attempts;
    const drainingAttemptOffsets = attemptTimes.filter(at => at >= removedAt).map(at => at - removedAt);
    emit('live_probe_drained', { grace_seconds: 6, late_attempt_offsets_ms: drainingAttemptOffsets });
    await pause(36000);
    emit('live_removal_measurement', { settled_attempts: attemptsAfterRemoval, final_attempts: attempts,
      attempt_offsets_after_removal_ms: attemptTimes.filter(at => at >= removedAt).map(at => at - removedAt) });
    check(attempts === attemptsAfterRemoval, 'Canary received a new connection after probe drain and removal');
    emit('live_observatory_stopped', { wait_seconds: 36, new_connection_attempts: attempts - attemptsAfterRemoval });
    return { add_outbound: true, remove_outbound: true, observer_detected: true,
      no_probes_after_drain_and_removal: true, draining_attempt_offsets_ms: drainingAttemptOffsets,
      runtime_inventory_restored: true, tag: probeTag };
  } finally {
    if (addAttempted && !removed) {
      try { invoke(target, 'rmo', [probeTag]); removed = !tags(target).includes(probeTag); }
      catch { emit('cleanup_pending', { tag: probeTag, watchdog_seconds: 180 }); }
    }
    if (watchdog && (!addAttempted || removed)) { try { process.kill(watchdog.pid, 'SIGTERM'); } catch {} }
    receiver.close();
  }
}

async function isolatedPositive(base) {
  const directory = fs.mkdtempSync(path.join(os.tmpdir(), 'backyard-grpc-probe-'));
  let processChild;
  const localHTTP = http.createServer((request, response) => { response.writeHead(204); response.end(); });
  let requests = 0;
  localHTTP.on('request', () => requests++);
  try {
    const port = await listen(localHTTP);
    const socketName = 'byr-isolated-' + id;
    const isolatedTarget = 'unix-abstract:' + socketName;
    const inbound = structuredClone(base.inbounds.find(item => item.tag === 'REMNAWAVE_API_INBOUND'));
    check(inbound, 'Missing API inbound template');
    inbound.tag = 'BYR_TEST_API_IN'; inbound.listen = '@' + socketName;
    const testConfig = {
      log: { loglevel: 'none' }, api: { tag: 'BYR_TEST_API', services: ['HandlerService', 'StatsService', 'RoutingService'] },
      inbounds: [inbound], outbounds: [{ tag: 'BASE_DIRECT', protocol: 'freedom' }],
      routing: { rules: [{ inboundTag: [inbound.tag], outboundTag: 'BYR_TEST_API' }],
        balancers: [{ tag: 'BYR_TEST_BALANCER', selector: ['BYR_TEST_DYNAMIC'], strategy: { type: 'leastPing' } }] },
      observatory: { subjectSelector: ['BYR_TEST_DYNAMIC'], probeURL: 'http://127.0.0.1:' + port + '/generate_204', probeInterval: '1s', enableConcurrency: true },
    };
    const filename = path.join(directory, 'config.json');
    fs.writeFileSync(filename, JSON.stringify(testConfig), { mode: 0o600 });
    processChild = cp.spawn(binary, ['run', '-config', filename], { stdio: 'ignore' });
    processChild.on('error', () => {});
    const ready = await until(() => { try { invoke(isolatedTarget, 'statssys'); return true; } catch { return false; } }, 10000);
    check(ready, 'Isolated Xray did not become ready');
    check(selected(isolatedTarget, 'BYR_TEST_BALANCER').length === 0, 'Isolated balancer not initially empty');
    const baseline = tags(isolatedTarget);
    invoke(isolatedTarget, 'ado', ['stdin:'], JSON.stringify({ outbounds: [{ tag: 'BYR_TEST_DYNAMIC', protocol: 'freedom' }] }));
    check(tags(isolatedTarget).includes('BYR_TEST_DYNAMIC'), 'Isolated AddOutbound not reflected in inventory');
    const chosen = await until(() => selected(isolatedTarget, 'BYR_TEST_BALANCER').includes('BYR_TEST_DYNAMIC'), 10000);
    check(chosen && requests > 0, 'Isolated observatory/balancer did not accept healthy dynamic outbound');
    check(processChild.exitCode === null, 'Isolated Xray exited');
    emit('isolated_dynamic_selected', { probe_requests: requests, selected_tag: 'BYR_TEST_DYNAMIC', xray_process_unchanged: true });
    invoke(isolatedTarget, 'rmo', ['BYR_TEST_DYNAMIC']);
    check(hash(tags(isolatedTarget)) === hash(baseline), 'Isolated inventory not restored');
    check(selected(isolatedTarget, 'BYR_TEST_BALANCER').length === 0, 'Removed isolated outbound still selected');
    await pause(1500);
    const settled = requests;
    await pause(1500);
    check(requests === settled, 'Isolated observatory continued probing removed outbound');
    return { add_outbound: true, healthy_observer_probe: true, least_ping_selected_dynamic: true,
      remove_outbound: true, removed_not_selected: true, observer_stopped: true, process_unchanged: processChild.exitCode === null };
  } finally {
    if (processChild && processChild.exitCode === null) {
      const exited = new Promise(resolve => processChild.once('exit', resolve));
      processChild.kill('SIGTERM');
      await Promise.race([exited, pause(3000)]);
      if (processChild.exitCode === null) { processChild.kill('SIGKILL'); await exited; }
    }
    localHTTP.closeAllConnections(); localHTTP.close();
    fs.rmSync(directory, { recursive: true, force: true });
  }
}

async function main() {
  const base = await config();
  const beforeHash = hash(base);
  const beforeProcesses = coreProcesses();
  check(beforeProcesses.length === 1, 'Expected one existing rw-core process');
  const baseline = tags(target);
  const initial = selected(target, 'FOREIGN_BALANCER');
  const version = cp.spawnSync(binary, ['version'], { encoding: 'utf8' }).stdout.split('\n')[0];
  emit('preflight', { version, runtime_tags: baseline, foreign_balancer_target: initial,
    observatory_service_enabled: base.api.services.includes('ObservatoryService'), mode: process.argv.includes('--apply') ? 'reversible-test' : 'read-only' });
  if (!process.argv.includes('--apply')) return;
  const result = {};
  try {
    result.live = await liveCanary(base, baseline);
    result.isolated = await isolatedPositive(base);
  } finally {
    result.base_config_unchanged = hash(await config()) === beforeHash;
    result.live_xray_process_unchanged = hash(coreProcesses()) === hash(beforeProcesses);
    result.runtime_inventory_restored = hash(tags(target)) === hash(baseline);
    emit('final_verification', result);
    check(result.base_config_unchanged && result.live_xray_process_unchanged && result.runtime_inventory_restored, 'Final baseline verification failed');
  }
}

for (const signal of ['SIGTERM', 'SIGINT']) {
  process.on(signal, () => {
    // Use only the random tag generated by this invocation. The independent
    // watchdog remains a fallback for hard kills and interrupted SSH sessions.
    try { invoke(target, 'rmo', [probeTag]); } catch {}
    process.exit(128 + (signal === 'SIGINT' ? 2 : 15));
  });
}
main().catch(error => { emit('failed', { error: error.message }); process.exitCode = 1; });
