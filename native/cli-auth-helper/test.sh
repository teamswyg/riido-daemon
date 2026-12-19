#!/bin/bash
set -euo pipefail
helper_dir="$(cd "$(dirname "$0")" && pwd)"
fixture_dir="$(mktemp -d "${TMPDIR:-/tmp}/riido-cli-auth-fixture.XXXXXX")"
trap 'rm -rf "$fixture_dir"' EXIT
swiftc -warnings-as-errors -D CLI_AUTH_HELPER_TESTING "$helper_dir"/Sources/*.swift "$helper_dir"/Tests/*.swift -o "$fixture_dir/fixtures"
"$fixture_dir/fixtures" "$helper_dir/Tests/testdata/installation-proof-v1.json" ${RIIDO_INSTALLATION_PROOF_FIXTURE_OUTPUT:+"$RIIDO_INSTALLATION_PROOF_FIXTURE_OUTPUT"}
bundle="$($helper_dir/build.sh "$fixture_dir")"
# The release-only startup probe must reject an unsigned bundle without
# constructing credential stores or asking for OS presence.
python3 - "$bundle/Contents/MacOS/riido-cli-auth-helper" <<'PREFLIGHT'
import subprocess, sys
probe = subprocess.run([sys.argv[1], '--preflight'], input=b'', capture_output=True, timeout=15)
assert probe.returncode == 1 and probe.stdout == b'', 'unsigned startup preflight accepted'
print('PASS: unsigned signing-only startup probe rejects without credential operations')
PREFLIGHT
# Session framing: each request line gets its own response while stdin stays open.
python3 - "$bundle/Contents/MacOS/riido-cli-auth-helper" <<'SESSION'
import json, subprocess, sys, select
helper = subprocess.Popen([sys.argv[1], '--session'], stdin=subprocess.PIPE, stdout=subprocess.PIPE)
request = json.dumps({'version': 1, 'operation': 'status', 'key': 'fixture_account_key_5900', 'interactive': True}) + '\n'
for attempt in range(128):
    helper.stdin.write(request.encode()); helper.stdin.flush()
    ready, _, _ = select.select([helper.stdout], [], [], 10)
    assert ready, 'session response did not arrive while stdin stayed open'
    response = json.loads(helper.stdout.readline())
    assert response['ok'] is False and response['error']['code'] == 'UNAVAILABLE', response
assert helper.wait(timeout=10) == 0, 'session failed to stop at its request cap'
helper.stdin.close()
print('PASS: unsigned helper answers each session line without waiting for EOF and exits at the 128-request limit')
SESSION
request='{"version":1,"operation":"status","key":"fixture_account_key_5900","interactive":false}'
response="$(printf '%s' "$request" | "$bundle/Contents/MacOS/riido-cli-auth-helper")"
confirm_request='{"version":1,"operation":"confirm","key":"fixture_account_key_5900","interactive":true}'
confirm_response="$(printf '%s' "$confirm_request" | "$bundle/Contents/MacOS/riido-cli-auth-helper")"
python3 - "$response" "$confirm_response" "$helper_dir" "$bundle/Contents/MacOS/riido-cli-auth-helper" <<'PYTHON'
import base64,json,subprocess,sys,time,datetime
import hashlib
responses = sys.argv[1:3]
vector = json.load(open(sys.argv[3]+'/Tests/testdata/installation-proof-v1.json'))
scope = {'resource':vector['Resource'], 'client_id':vector['ClientID']}
proof = dict(scope, installation_intent=vector['IntentID'], challenge_hash=vector['ChallengeHash'],
             key_fingerprint=vector['KeyFingerprint'], code=vector['Code'], redirect_uri=vector['RedirectURI'],
             code_challenge=vector['CodeChallenge'], state=vector['State'], expires_at=int(time.time())+300)
link_proof = dict(scope, installation_id='fixture-installation', intent_id='fixture-intent', challenge_hash='a'*64,
                  key_fingerprint=vector['KeyFingerprint'], expected_device_id='fixture-device', approved_principal_id='fixture-owner',
                  expires_at=datetime.datetime.fromtimestamp(time.time()+300,datetime.timezone.utc).strftime('%Y-%m-%dT%H:%M:%SZ'))
repair_proof = dict(scope, request_id='A'*43, key_fingerprint=vector['KeyFingerprint'], recovery_hash='a'*64)
transfer_repair_proof=dict(repair_proof, original_request_id="B"*42+"A")
bootstrap_proof=dict(link_proof, intent_id='A'*43, phase='prepare', transition_id='B'*42+'A', previous_boot_digest='')
transfer_proof=dict(link_proof, intent_id='A'*43, previous_device_id='source-device', previous_link_revision='2')
same_device = dict(repair_proof, resource='https://monolith.api.riido.io', installation_id='fixture-installation',
                   expected_device_id='dev_'+'3'*32, owner_principal_id='fixture-owner', next_secret_hash='5'*64)
for operation, payload in [('installation-same-device-recovery-proof',same_device),('installation-transfer-repair-proof',transfer_repair_proof),('installation-device-transfer-proof',transfer_proof),('installation-device-bootstrap-proof',bootstrap_proof),('installation-repair-proof',repair_proof),('installation-key',scope),('installation-existing-key',scope),('installation-proof',proof),('installation-device-link-proof',link_proof)]:
    parts = (b'riido-cli-installation-key.v1', payload['resource'].encode(), payload['client_id'].encode())
    scope_key = hashlib.sha256(b''.join(len(part).to_bytes(4,'big') + part for part in parts)).hexdigest()
    request = {'version':1,'operation':operation,'key':scope_key,
               'interactive':True,'value':base64.b64encode(json.dumps(payload).encode()).decode()}
    responses.append(subprocess.run([sys.argv[4]], input=json.dumps(request),text=True,capture_output=True,check=True,timeout=10).stdout)
for body in responses:
    response=json.loads(body)
    assert response['version']==1 and response['ok'] is False
    assert response['error']['code']=='UNAVAILABLE'
    assert 'data' not in response
print('PASS: unsigned helper refuses credential/confirmation/installation key/existing key/OAuth proof/device-link proof/transfer proof/bootstrap proof/repair proof/transfer repair proof/same-device recovery proof before keychain or OS access')
PYTHON
