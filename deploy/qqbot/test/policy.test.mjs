import test from 'node:test';
import assert from 'node:assert/strict';
import { routeEvent, scopeKey, authorized, isImageStatusQuestion } from '../src/policy.mjs';
const c = { bot_id: '123', groups: ['456'], private_users: ['789'], business_commands: ['签到', '余额', '绑定', '转账', '画图', '生图'] };
const event = text => ({ self_id: 123, post_type: 'message', message_type: 'group', group_id: 456, user_id: 789, message: [{ type: 'text', data: { text } }] });
test('financial commands have exactly one business destination', () => {
	assert.equal(routeEvent(event('/领码'), c), 'business');
	assert.equal(routeEvent(event('/领码 余额'), c), 'business');
  for (const text of ['签到', '/签到', '余额', '/转账 123 1', '@nickname', '/未来业务']) assert.equal(routeEvent(event(text), c), text === '@nickname' ? 'chat' : 'business');
});
test('chat and clear use DSH; foreign identities and groups are dropped', () => {
  for (const text of ['你好', '/聊天 你好', '/清空']) assert.equal(routeEvent(event(text), c), 'chat');
  assert.equal(routeEvent({ ...event('你好'), self_id: 999 }, c), 'drop');
  assert.equal(routeEvent({ ...event('你好'), group_id: 999 }, c), 'drop');
  assert.equal(routeEvent({ ...event('你好'), user_id: 123 }, c), 'drop');
});
test('explicit binding messages and full tokens bypass the model; active short codes use the ingress session check', () => {
  for (const text of ['绑定', '/绑定 a1b2c3d4', '12345678901234567890_-AB', 'me@example.com']) assert.equal(routeEvent({ ...event(text), message_type: 'private' }, c), 'business');
  assert.equal(routeEvent({ ...event('你好呀'), message_type: 'private' }, c), 'chat');
  assert.equal(routeEvent({ ...event('你好呀'), message_type: 'private', user_id: 999 }, c), 'business');
});

test('malformed gateway messages are rejected without crashing the router', () => {
  for (const value of [null, [], 'hello', { ...event('你好'), message: '你好' }, { ...event('你好'), message: [null] }]) assert.equal(routeEvent(value, c), 'drop');
});
test('complete personal queries reach the site; keyword discussions stay in chat', () => {
  for (const text of ['查下我的余额', '我让你查下我的余额', '帮我查一下余额', '查看我的用量', '我的用量', '我今天用了多少用量', '我还有多少次抽奖', '我还有几次抽奖']) assert.equal(routeEvent(event(text), c), 'business');
  for (const text of ['余额是什么', '余额不足该怎么办', '帮我看一下他的余额', '我没让你查下我的余额', '不要查询我的余额', '“查下我的余额”是什么意思', '查下我的余额再转账', '帮我修改余额', '今天的用量怎么统计']) assert.equal(routeEvent(event(text), c), 'chat', text);
  assert.equal(routeEvent({...event('查下我的余额'), message:[{type:'at',data:{qq:'999'}},...event('查下我的余额').message]},c),'drop');
});
test('private account questions can follow a receipt acknowledgement, not arbitrary instructions or quoted text', () => {
  const privateEvent = text => ({ ...event(text), message_type: 'private' });
  for (const text of ['使用记录', '/使用记录', '我现在有多少次抽奖次数', '我现在的余额是多少？', '已经到我手上了，帮我查下我的抽奖次数', '图收到了，看看我目前的用量']) {
    assert.equal(routeEvent(privateEvent(text), c), 'business', text);
  }
  for (const text of ['不是已经生成了图片吗？', '已经收到了，不要查我的余额', '他说，帮我查下我的抽奖次数', '图收到了，查下他的余额', '收到图片了，查余额再转账']) {
    assert.equal(routeEvent(privateEvent(text), c), 'chat', text);
  }
  const quoted = privateEvent('已经到我手上了，帮我查下我的抽奖次数');
  quoted.message.unshift({ type: 'reply', data: { id: '42' } });
  assert.equal(routeEvent(quoted, c), 'chat');
  assert.equal(routeEvent(event('已经到我手上了，帮我查下我的抽奖次数'), c), 'chat');
});
test('image status questions are distinct from new drawings, explanations and receipt acknowledgements', () => {
  for (const text of ['不是已经生成了图片吗？', '图画好了没', '刚才那张图发出来了吗', '为什么还没收到图片', '我的图呢', '图片好了吗？', '图片生成了？', '怎么还没出图？']) {
    assert.equal(isImageStatusQuestion(text), true, text);
  }
  for (const text of ['发图', '生成图片', '你能生成图片吗？', '你收到图片了吗？', '图片怎么生成？', '图收到了', '收到图片了', '请重新画一张猫', '如何知道图片发了吗？']) {
    assert.equal(isImageStatusQuestion(text), false, text);
  }
});
test('private users and groups never share a memory scope', () => {
  const a = { bot: '123', sender: '789', chat: '456', message_id: '99', group: true };
  assert.notEqual(scopeKey(a), scopeKey({ ...a, sender: '111' }));
  assert.notEqual(scopeKey(a), scopeKey({ ...a, chat: '777' }));
  assert.notEqual(scopeKey(a), scopeKey({ ...a, group: false }));
  assert.throws(() => scopeKey({ ...a, sender: '../private' }));
  assert.equal(authorized('token', 'token'), true);
  assert.equal(authorized('other', 'token'), false);
});

test('only permitted pokes targeting the bot reach chat while other notices keep their business route', () => {
  const poke = { post_type: 'notice', notice_type: 'notify', sub_type: 'poke', self_id: 123, user_id: 789, target_id: 123, time: 1700000000 };
  assert.equal(routeEvent(poke, c), 'chat');
  assert.equal(routeEvent({ ...poke, group_id: 456 }, c), 'chat');
  for (const rejected of [{ ...poke, target_id: 888 }, { ...poke, user_id: 123 }, { ...poke, user_id: 999 }, { ...poke, self_id: 999 }, { ...poke, group_id: 999 }]) {
    assert.equal(routeEvent(rejected, c), 'drop');
  }
  for (const disabled of [{ ...c, enabled: false }, { ...c, chat_disabled: true }, { ...c, group_policies: [{ group_id: '456', disable_chat: true }] }]) {
    assert.equal(routeEvent({ ...poke, group_id: 456 }, disabled), 'drop');
  }
  assert.equal(routeEvent({ ...poke, notice_type: 'group_increase', sub_type: 'approve' }, c), 'business');
});
