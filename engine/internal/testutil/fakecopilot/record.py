# SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
# SPDX-License-Identifier: GPL-3.0-or-later
"""Offline Copilot terminal probe. Only structured observations leave the temporary home."""
import json
import os
from pathlib import Path
import re
import select
import shutil
import signal
import struct
import sys
import tempfile
import threading
import time
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer

if 'serve-mcp' in sys.argv:
    for line in sys.stdin:
        m = json.loads(line)
        if 'id' not in m:
            continue
        result = {
            'initialize': dict(protocolVersion=m.get('params', {}).get('protocolVersion'),
                               capabilities={'tools': {}}, serverInfo=dict(name='koecode', version='1')),
            'tools/list': dict(tools=[dict(name='ping', description='ping',
                                          inputSchema=dict(type='object', properties={}))])
        }.get(m['method'], dict(content=[dict(type='text', text='pong')]))
        print(json.dumps(dict(jsonrpc='2.0', id=m['id'], result=result)), flush=True)
    sys.exit()

hooks = []
trace = []
class Model(BaseHTTPRequestHandler):
    def log_message(self, *args):
        pass

    def reply(self, body, code=200):
        data = json.dumps(body).encode()
        self.send_response(code)
        self.send_header('Content-Type', 'application/json')
        self.send_header('Content-Length', str(len(data)))
        self.end_headers()
        self.wfile.write(data)

    def do_GET(self):
        self.reply(dict(data=[dict(id='scripted', object='model')]))

    def do_POST(self):
        req = json.loads(self.rfile.read(int(self.headers['Content-Length'])))
        if self.path.startswith('/hook/'):
            if 'hook_event_name' not in req:
                req['route'] = self.path.split('/')[-1]
            hooks.append(req)
            trace.append(req.get('hook_event_name', self.path))
            return self.reply({})
        last = req['messages'][-1]
        text = str(last.get('content'))
        tool = None
        if req.get('tools') and last['role'] == 'user':
            if '[fail]' in text:
                return self.reply(dict(error=dict(message='scripted failure', type='invalid_request_error')), 400)
            if '[run]' in text or '[slow]' in text:
                if os.name == 'nt':
                    tool = ('powershell', dict(command='Start-Sleep 30' if '[slow]' in text else 'New-Item marker', description='test'))
                else:
                    tool = ('bash', dict(command='sleep 30' if '[slow]' in text else 'touch marker', description='test'))
            if '[ping]' in text:
                tool = ('koecode-ping', {})
            if '[delegate]' in text:
                tool = ('task', dict(description='test', name='research', agent_type='explore', prompt='reply ok', mode='sync'))
        msg = dict(role='assistant', content='Done.')
        if tool:
            msg = dict(role='assistant', content=None, tool_calls=[dict(id='call_1', type='function',
                       function=dict(name=tool[0], arguments=json.dumps(tool[1])))])
        base = dict(id='chatcmpl-1', model='scripted', created=int(time.time()))
        usage = dict(prompt_tokens=100, completion_tokens=5, total_tokens=105)
        finish = 'tool_calls' if tool else 'stop'
        if not req.get('stream'):
            return self.reply(dict(base, object='chat.completion', usage=usage,
                                   choices=[dict(index=0, message=msg, finish_reason=finish)]))
        self.send_response(200)
        self.send_header('Content-Type', 'text/event-stream')
        self.end_headers()
        if tool:
            msg['tool_calls'][0]['index'] = 0
        for delta, reason in [(msg, None), ({}, finish), (None, None)]:
            data = dict(base, object='chat.completion.chunk', choices=[])
            if delta is None:
                data['usage'] = usage
            else:
                data['choices'].append(dict(index=0, delta=delta, finish_reason=reason))
            self.wfile.write(('data: '+json.dumps(data)+'\n\n').encode())
        self.wfile.write(b'data: [DONE]\n\n')

def drive(root, steps, args):
    config = root / '.copilot'
    config.mkdir(exist_ok=True)
    work = root / 'work'
    work.mkdir(exist_ok=True)
    (config/'config.json').write_text(json.dumps(dict(trustedFolders=[str(work)])))
    (config/'settings.json').write_text('{"sidebar":{"enabled":true}}')
    plugin = root/'plugin'
    (plugin/'hooks').mkdir(parents=True, exist_ok=True)
    (plugin/'plugin.json').write_text('{"name":"probe","version":"1.0.0"}')
    events = 'SessionStart SessionEnd UserPromptSubmit PreToolUse PostToolUse PostToolUseFailure Stop Notification SubagentStart SubagentStop PreCompact'
    rules = {e:[dict(type='http', url=url+'/hook/'+e, timeoutSec=5)] for e in events.split()}
    (plugin/'hooks/hooks.json').write_text(json.dumps(dict(version=1, hooks=rules)))
    mcp = dict(command=sys.executable, args=['-I', str(Path(__file__).resolve()), 'serve-mcp'], tools=['*'])
    (root/'mcp.json').write_text(json.dumps(dict(mcpServers=dict(koecode=mcp))))
    argv = [shutil.which('copilot'), '--no-auto-update', '--no-ask-user', '--plugin-dir', str(plugin),
            '--additional-mcp-config', '@'+str(root/'mcp.json'), *args]
    env = dict(PATH=os.environ['PATH'], HOME=str(root), TMPDIR=str(root), TERM='xterm-256color',
               LANG='en_US.UTF-8', COPILOT_OFFLINE='true', COPILOT_AUTO_UPDATE='false',
               COPILOT_PROVIDER_TYPE='openai', COPILOT_PROVIDER_BASE_URL=url+'/v1',
               COPILOT_PROVIDER_API_KEY='scripted', COPILOT_MODEL='scripted', COPILOT_HOOK_ALLOW_LOCALHOST='1')
    if os.name == 'nt':
        return drive_windows(root, work, argv, env, steps)
    import fcntl
    import pty
    import termios
    pid, fd = pty.fork()
    if not pid:
        os.chdir(work)
        os.execve(argv[0], argv, env)
    fcntl.ioctl(fd, termios.TIOCSWINSZ, struct.pack('HHHH', 45, 140, 0, 0))
    buf = b''
    try:
        for step in [8, *steps, 5]:
            if isinstance(step, str):
                os.write(fd, step.encode())
                step = .25
            end = time.monotonic()+step
            while time.monotonic() < end:
                if select.select([fd], [], [], .05)[0]:
                    data = os.read(fd, 65536)
                    if not data:
                        return
                    if b'\x1b[c' in data or b'\x1b[0c' in data:
                        os.write(fd, b'\x1b[?62;22c')
                    buf += data
                    consumed = 0
                    for match in re.finditer(rb'\x1b\[\?2004[hl]|\x1b\]7501;([^\x07\x1b]+)(?:\x07|\x1b\\)', buf):
                        trace.append(match[0].decode())
                        if match[1]:
                            reports.append(match[1].decode())
                        consumed = match.end()
                    buf = buf[consumed:][-256:]
    finally:
        os.close(fd)
        try:
            os.kill(pid, signal.SIGTERM)
        except ProcessLookupError:
            pass
        os.waitpid(pid, 0)

def drive_windows(root, work, argv, env, steps):
    from winpty import Backend, PtyProcess
    # npm installs a .cmd shim. ConPTY starts the native executable.
    argv[0] = shutil.which('copilot.exe') or str(next(
        (Path(os.environ['APPDATA'])/'npm/node_modules/@github/copilot').rglob('copilot.exe')))
    config = root / '.copilot'
    start = len(reports)
    env.update({k:os.environ[k] for k in ['SystemRoot','COMSPEC','PATHEXT','WINDIR']})
    env.update(USERPROFILE=str(root),COPILOT_HOME=str(config),TEMP=str(root),TMP=str(root),
               APPDATA=str(root),LOCALAPPDATA=str(root))
    p=PtyProcess.spawn(argv,cwd=str(work),env=env,dimensions=(45,140),backend=Backend.ConPTY)
    def drain():
        buf=''
        try:
            while p.isalive():
                data=p.read(65536)
                if '\x1b[c' in data or '\x1b[0c' in data:
                    p.write('\x1b[?62;22c')
                buf+=data
                consumed=0
                for m in re.finditer(r'\x1b\[\?2004[hl]|\x1b\]7501;([^\x07\x1b]+)(?:\x07|\x1b\\)',buf):
                    trace.append(m[0])
                    if m[1]:
                        reports.append(m[1])
                    consumed=m.end()
                buf=buf[consumed:][-256:]
        except (EOFError,OSError):
            pass
    threading.Thread(target=drain,daemon=True).start()
    try:
        for _ in range(300):
            if 'state=idle:app=copilot' in reports[start:]:
                break
            time.sleep(.1)
        else:
            raise TimeoutError('no idle report')
        for step in [3,*steps,10]:
            if isinstance(step,str):
                p.write(step if len(step)==1 or step.startswith('\x1b') else '\x1b[200~'+step+'\x1b[201~')
                step=.55
            time.sleep(step)
    finally:
        # A graceful exit also releases the saved session before --resume.
        if p.isalive():
            p.write('/quit')
            time.sleep(.5)
            p.write('\r')
        for _ in range(60):
            if not p.isalive():
                break
            time.sleep(.1)
        if p.isalive():
            p.terminate(force=True)

cases = {
 'draft':['draft','\x13','first','\r',4,'\r',4,'old','\x13','\x13','second','\r'],
 'switch':['first','\r',4,'/new','\r',5,'second','\r',5,'/resume','\r',2,'\x1b[B','\r',7,'third','\r'],
 'allow':['[run]', '\r', 5, '1'], 'deny':['[run]', '\r', 5, '\x1b'],
 'interrupt':['[run]', '\r', 5, '\x03'], 'cancel':['[slow]', '\r', 5, '\x03'], 'error':['[fail]', '\r'],
 'clear':['first','\r',4,'/clear','\r',5,'second','\r'],
 'resume':['first','\r'], 'steer':['[slow]','\r',4,'more','\r',3,'\x03'],
 'subagent':['[delegate]','\r',7], 'compact':['first','\r',5,'/compact','\r',8],
 'mcp':['[ping]','\r',5,'1'], 'allowed':['[ping]','\r'],
 'sidebar':['one','\r',5,'/new','\r',5,'two','\r',5,'\x1b[D',1,'\x1b[B','\r',5,'three','\r'],
}
def select_fields(obj, fields):
    return {k:obj[k] for k in fields.split() if k in obj}


def project(raw):
    # Allowlist fields so instructions, paths and local configuration stay private.
    hooks = [select_fields(h, 'route sessionId agentId agentType agent_id agent_type hook_event_name session_id source reason prompt tool_name tool_use_id tool_input notification_type stop_reason')
             for h in raw['hooks']]
    logs = {}
    for sid, events in raw['logs'].items():
        logs[sid] = []
        for e in events:
            kind, data = e['type'], e['data']
            if not kind.startswith(('user.', 'assistant.', 'tool.execution_', 'permission.', 'abort',
                                    'session.error', 'session.start', 'session.usage_record',
                                    'session.compaction_', 'subagent.')):
                continue
            d = select_fields(data, 'copilotVersion delivery toolCallId toolName success requestId decisionSource reason statusCode model outputTokens')
            if kind in ('assistant.message', 'user.message'):
                d.update(select_fields(data, 'content'))
            if kind == 'session.error':
                d.update(select_fields(data, 'message'))
            for field, keys in [('permissionRequest','kind toolCallId toolName serverName fullCommandText'),
                                ('usage','model inputTokens outputTokens cacheWriteTokens cacheReadTokens'),
                                ('shellExecution','exitCode'), ('result','kind')]:
                if isinstance(data.get(field), dict):
                    d[field] = select_fields(data[field], keys)
            logs[sid].append(dict(type=kind, data=d))
    return dict(hooks=hooks, reports=raw['reports'], logs=logs)


name = sys.argv[1]
reports = []
with tempfile.TemporaryDirectory(ignore_cleanup_errors=True) as tmp, ThreadingHTTPServer(('127.0.0.1', 0), Model) as server:
    url = 'http://127.0.0.1:'+str(server.server_port)
    threading.Thread(target=server.serve_forever, daemon=True).start()
    root = Path(tmp).resolve()
    drive(root, cases[name], ['--allow-tool','koecode(ping)'] if name=='allowed' else [])
    if name=='resume':
        sid = next((root/'.copilot/session-state').glob('*/events.jsonl')).parent.name
        drive(root, ['second','\r'], ['--resume',sid])
    server.shutdown()
    logs = {p.parent.name:list(map(json.loads,p.read_text(encoding="utf-8").splitlines()))
            for p in (root/'.copilot/session-state').glob('*/events.jsonl')}
    print(json.dumps(dict(trace=trace, **project(dict(hooks=hooks, reports=reports, logs=logs))), indent=2))
