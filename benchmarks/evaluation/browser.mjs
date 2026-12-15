// Black-box public UI smoke test against a fresh local Chrome profile.
import assert from 'node:assert/strict';
import {spawn} from 'node:child_process';
import {readFile} from 'node:fs/promises';
import {once} from 'node:events';
import {setTimeout as delay} from 'node:timers/promises';

const [chrome, profile, url] = process.argv.slice(2);
const child = spawn(chrome, ['--headless', '--disable-background-networking', '--no-first-run',
  '--remote-debugging-port=0', '--user-data-dir=' + profile, url], {stdio: 'ignore'});
const deadline = Date.now() + 24000;
async function until(probe) {
  while (Date.now() < deadline && child.exitCode === null) {
    const value = await probe();
    if (value) return value;
    await delay(100);
  }
  throw new Error('Chrome fixture check timed out');
}

try {
  const port = await until(async () => (await readFile(profile + '/DevToolsActivePort', 'utf8')
    .catch(() => '')).split('\n')[0]);
  const target = await until(async () => (await (await fetch('http://127.0.0.1:' + port + '/json/list'))
    .json()).find(t => t.type === 'page' && t.url === url));
  const socket = new WebSocket(target.webSocketDebuggerUrl);
  await once(socket, 'open');
  let id = 0;
  async function evaluate(expression) {
    const message = once(socket, 'message');
    socket.send(JSON.stringify({id: ++id, method: 'Runtime.evaluate', params: {expression, returnByValue: true}}));
    const reply = JSON.parse((await message)[0].data);
    assert.equal(reply.id, id);
    assert.ok(!reply.result.exceptionDetails);
    return reply.result.result.value;
  }
  await until(() => evaluate('!!document.querySelector("[data-testid=token-input]")'));
  await evaluate(`{
    const token = document.querySelector('[data-testid=token-input]');
    Object.getOwnPropertyDescriptor(HTMLInputElement.prototype, 'value').set.call(token, 'fixture-token-alpha-reader');
    token.dispatchEvent(new Event('input', {bubbles: true}));
  }`);
  await evaluate("document.querySelector('[data-testid=list-btn]').click()");
  await until(() => evaluate("document.querySelector('[data-testid=tasks-list]').children.length === 2"));
  const list = await evaluate("document.querySelector('[data-testid=tasks-list]').innerText");
  assert.ok(list.includes('Verify baseline task list') && list.includes('Review tenant isolation checks'));
  assert.ok(!list.includes('task-beta'));
  await evaluate("document.querySelector('[data-testid=abort-btn]').click()");
  await until(() => evaluate("document.querySelector('[data-testid=error-out]').innerText.includes('aborted')"));
  socket.close();
} finally {
  if (child.exitCode === null) {
    child.kill();
    await once(child, 'exit');
  }
}
