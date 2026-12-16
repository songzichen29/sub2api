import test from 'node:test';
import assert from 'node:assert/strict';
import { once } from 'node:events';
import { mkdtempSync, rmSync } from 'node:fs';
import { tmpdir } from 'node:os';
import { join } from 'node:path';
import { Store } from '../src/store.mjs';
import { createBridge } from '../src/bridge.mjs';

test('model failover preserves committed history and reports the backup review route', async t => {
  const dir = mkdtempSync(join(tmpdir(), 'qqbot-fallback-'));
  const store = new Store(join(dir, 'db'), join(dir, 'raw'));
  const config = {
    enabled: true,
    bot_id: '123',
    groups: ['456'],
    private_users: ['789'],
    owners: ['789'],
    business_commands: [],
    model: 'primary',
    model_base_url: 'https://primary.example.invalid/v1',
    model_api_key: 'primary-key',
    backup_connection: { model: 'backup', model_base_url: 'https://backup.example.invalid/v1', model_api_key: 'backup-key' },
    persona: 'test',
    total_daily_chat_limit: 20,
    daily_chat_limit: 10,
    cooldown_seconds: 0,
    context_window_tokens: 8192,
    max_output_tokens: 128,
    ambient_daily_calls: 20,
    ambient_daily_replies: 10,
    ambient_hourly_replies: 10,
    ambient_media_daily_calls: 10
  };
  let failReview = false;
  let failure, closeFailure, backupFailure, primaryAnswer;
  let backupRuns = 0;
  let primaryRuns = 0;
  let fallbackContext;
  const makeHarness = async ({ env }) => ({
    start: async () => {},
    close: async () => {
      if (closeFailure) throw closeFailure;
    },
    session: () => ({
      id: `session-${env.QQBOT_MODEL}`,
      run: async blocks => {
        const context = JSON.parse(blocks[0].text);
        if (env.QQBOT_MODEL === 'primary') {
          primaryRuns++;
          if (failure) throw failure;
          if (primaryAnswer) return { finalResponse: primaryAnswer };
          if (failReview || primaryRuns === 2) {
            failReview = false;
            throw Object.assign(new Error('connection refused'), { code: 'ECONNREFUSED' });
          }
          return { finalResponse: '主模型答复' };
        }
        backupRuns++;
        if (backupFailure) throw backupFailure;
        fallbackContext = context;
        return { finalResponse: '备用模型答复' };
      }
    })
  });
  const bridge = createBridge({
    config: { snapshot: () => config, checkEvent: async () => ({ allowed: true }) },
    token: 'test-token', store, root: dir, makeHarness
  });
  bridge.server.listen(0, '127.0.0.1');
  await once(bridge.server, 'listening');
  t.after(async () => {
    await bridge.close();
    store.db.close();
    rmSync(dir, { recursive: true, force: true });
  });

  const post = async (path, body) => {
    const response = await fetch(`http://127.0.0.1:${bridge.server.address().port}${path}`, {
      method: 'POST',
      headers: { 'x-bridge-token': 'test-token', 'Content-Type': 'application/json' },
      body: JSON.stringify(body)
    });
    return { status: response.status, body: await response.json() };
  };
  const turn = async (message_id, text) => post('/turn', {
    bot: '123', chat: '456', sender: '789', group: true, message_id, text
  });

  const first = await turn('1', '之前我们约好周五爬山');
  assert.equal(first.status, 200);
  assert.equal((await post('/delivery/claim', { id: first.body.id })).body.claimed, true);
  assert.equal((await post('/delivery/finish', { id: first.body.id, status: 'sent', message_ids: ['-101'] })).body.ok, true);
  assert.ok(store.conversation('123:group:456'));
  assert.deepEqual(store.history('123:group:456').map(row => row.text), ['之前我们约好周五爬山', '主模型答复']);

  const second = await turn('2', '那现在有什么安排？');
  assert.equal(second.status, 200);
  assert.equal(second.body.text, '备用模型答复');
  assert.deepEqual(fallbackContext.conversation_memory.messages.map(row => row.text), [
    '之前我们约好周五爬山', '主模型答复'
  ]);
  assert.doesNotMatch(JSON.stringify(fallbackContext.conversation_memory.messages), /那现在有什么安排/u);

  failReview = true;
  const review = await bridge.review({ id: 1, run: 'test-run', group_id: '456', question: '周末适合做什么？', test_answer: true }, config);
  assert.equal(review.actual, 'chat');
  assert.equal(review.answer, '备用模型答复');
  assert.equal(review.model_route, 'chat / 备 / backup');

  const run = () => bridge.review({ id: 2, run: 'review', group_id: '456', question: '周末适合做什么？', test_answer: true }, config);
  closeFailure = Object.assign(new Error('close'), { code: 'ECONNREFUSED' });
  const main = await run();
  assert.equal(main.answer, '主模型答复');
  assert.equal(main.model_route, 'chat / 主 / primary');
  for (const code of ['ETIMEDOUT', 'ECONNRESET', 'model_turn_failed']) {
    failure = Object.assign(new Error('upstream'), { code });
    assert.equal((await run()).actual, 'error');
  }
  closeFailure = failure = undefined;
  primaryAnswer = 'backup-key';
  const blocked = await run();
  assert.equal(blocked.actual, 'error');
  assert.equal(blocked.answer, '');
  assert.equal(backupRuns, 2);
  primaryAnswer = undefined;
  failure = Object.assign(new Error('rate limited'), { status: 429 });
  backupFailure = Object.assign(new Error('refused'), { code: 'ECONNREFUSED' });
  const failed = await run();
  assert.equal(failed.actual, 'error');
  assert.equal(failed.answer, '');
  assert.equal(backupRuns, 3);
});
