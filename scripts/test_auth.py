import json
import uuid
import urllib.request
import urllib.error
import subprocess
import time
from pathlib import Path

BASE = 'http://127.0.0.1:8091'
config = dict(line.split('=', 1) for line in Path('/opt/ai-cluster/config/master-test.env').read_text().splitlines() if '=' in line)
assert config['CLUSTER_BIND'] == '127.0.0.1:8091'
assert config['CLUSTER_DB'] == '/opt/ai-cluster/data/cluster-test.db'
admin = config['CLUSTER_TOKEN']

def request(path, token=None, data=None):
    headers = {'Accept': 'application/json'}
    if token:
        headers['Authorization'] = 'Bearer ' + token
    body = None
    if data is not None:
        body = json.dumps(data).encode()
        headers['Content-Type'] = 'application/json'
    req = urllib.request.Request(BASE + path, data=body, headers=headers)
    try:
        with urllib.request.urlopen(req, timeout=10) as resp:
            return resp.status, json.loads(resp.read())
    except urllib.error.HTTPError as err:
        raw = err.read()
        try:
            body = json.loads(raw)
        except ValueError:
            body = None
        return err.code, body

def check(name, result, expected):
    code, body = result
    if code != expected:
        raise RuntimeError(f'FAIL: {name}: HTTP {code}, expected {expected}')
    print(f'PASS: {name} [HTTP {code}]', flush=True)
    return body

def require(condition, name):
    if not condition:
        raise RuntimeError('FAIL: ' + name)
    print('PASS: ' + name, flush=True)

node = {'id': uuid.uuid4().hex, 'hostname': 'Test-Worker', 'os': 'windows', 'arch': 'amd64', 'version': '0.3.0-test', 'available': True, 'gpus': [{'name': 'Simulated GPU', 'vendor': 'AMD', 'backend': 'Vulkan', 'vram_total_mb': 8192, 'vram_free_mb': 7000}]}
health = check('Master health', request('/health'), 200)
require(health.get('version') == '0.2.0' and health.get('inference') is False, 'Correct test master version and role')
check('Reject unauthenticated admin access', request('/api/v1/nodes'), 401)
check('Reject invalid invitation', request('/api/v1/nodes/enroll', '0'*64, node), 401)
invitation = check('Generate invitation', request('/api/v1/admin/invitations', admin, {}), 201)['invitation']
credential = check('Enroll worker', request('/api/v1/nodes/enroll', invitation, node), 201)['worker_token']
try:
    check('Reject invitation reuse', request('/api/v1/nodes/enroll', invitation, dict(node, id=uuid.uuid4().hex)), 401)
    check('Authenticated heartbeat', request('/api/v1/nodes/heartbeat', credential, node), 200)
    check('Reject node impersonation', request('/api/v1/nodes/heartbeat', credential, dict(node, id=uuid.uuid4().hex)), 401)
    check('Reject worker access to admin API', request('/api/v1/nodes', credential), 401)
    check('Reject worker creation of invitations', request('/api/v1/admin/invitations', credential, {}), 401)
    check('Reject admin token as worker credential', request('/api/v1/nodes/heartbeat', admin, node), 401)
    status = check('Cluster status', request('/api/v1/cluster/status', admin), 200)
    require(status['online_nodes'] >= 1 and status['vram_total_mb'] >= 8192 and status['vram_free_mb'] >= 7000, 'GPU resources included in cluster status')
    nodes = check('List nodes', request('/api/v1/nodes', admin), 200)
    registered = next(n for n in nodes if n['id'] == node['id'])
    require(registered['gpus'] == node['gpus'], 'GPU inventory persisted correctly')
    require(credential not in json.dumps(nodes), 'Worker credential not exposed in node list')
    print('Cluster status:', json.dumps(status, indent=2), flush=True)
    subprocess.run(['systemctl', 'restart', 'ai-cluster-master-test.service'], check=True)
    for _ in range(30):
        try:
            if request('/health')[0] == 200:
                break
        except OSError:
            pass
        time.sleep(0.5)
    else:
        raise RuntimeError('Test master did not restart')
    nodes = check('List nodes after restart', request('/api/v1/nodes', admin), 200)
    require(any(n['id'] == node['id'] and n['gpus'] == node['gpus'] for n in nodes), 'Node and GPU inventory survive restart')
    check('Credential survives restart', request('/api/v1/nodes/heartbeat', credential, node), 200)
    check('Invitation remains consumed after restart', request('/api/v1/nodes/enroll', invitation, dict(node, id=uuid.uuid4().hex)), 401)
    check('Revoke worker', request('/api/v1/admin/nodes/revoke', admin, {'node_id': node['id']}), 200)
    check('Reject revoked credential', request('/api/v1/nodes/heartbeat', credential, node), 401)
    nodes = check('List active registry', request('/api/v1/nodes', admin), 200)
    require(not any(n['id'] == node['id'] for n in nodes), 'Revoked node excluded from active registry')
finally:
    # Clean up the synthetic node even if a test fails.
    request('/api/v1/admin/nodes/revoke', admin, {'node_id': node['id']})
print('\nALL AUTHENTICATION AND PERSISTENCE TESTS PASSED', flush=True)
