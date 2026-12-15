import test from 'node:test';
import assert from 'node:assert/strict';
import { validateArgs } from '@deepseek-ai/dsh-tools';
import { apply } from '../src/dsh-tools-plugin.mjs';
import { analysisTools, toolDefinitions } from '../src/tool-definitions.mjs';

function register(names) {
  const original = process.env.QQBOT_TOOL_NAMES;
  const registered = [];
  try {
    process.env.QQBOT_TOOL_NAMES = JSON.stringify(names);
    apply({ tools: { register(tool) { registered.push(tool); } } });
    return registered;
  } finally {
    if (original === undefined) delete process.env.QQBOT_TOOL_NAMES;
    if (original !== undefined) process.env.QQBOT_TOOL_NAMES = original;
  }
}

test('the SDK receives only the selected tools and validates nested plans, not caller identity', () => {
  assert.deepEqual(register([]), []);
  assert.deepEqual(register(['list_voices']).map(tool => tool.name), ['list_voices']);
  const registered = register(analysisTools);
  assert.deepEqual(registered.map(tool => tool.name), analysisTools);
  const { parameters } = toolDefinitions.find(tool => tool.name === 'community_analyze');
  const args = { steps: [
    { op: 'members', as: 'a', group_id: '456', active_days: 7 },
    { op: 'site_bound', as: 'b' },
    { op: 'difference', as: 'outside', inputs: ['b', 'a'] }
  ], compare_all: true, usage_days: 30 };
  assert.deepEqual(validateArgs(parameters, args), []);
  for (const bad of [{ op: 'raw_sql', as: 'all' }, { op: 'previous', as: 'last', member_id: '790' },
    { op: 'site_bound' }, { op: 'members', as: 'a', active_days: '7' }]) {
    assert.notDeepEqual(validateArgs(parameters, { steps: [bad] }), []);
  }
  for (const key of ['member_id', 'analysis_session', 'message_id', 'bot_id']) assert.equal(Object.hasOwn(parameters, key), false);
});

test('every QQ tool registers with the pinned SDK and image formats stay optional', () => {
  const registered = register(toolDefinitions.map(tool => tool.name));
  assert.deepEqual(registered.map(tool => tool.name), toolDefinitions.map(tool => tool.name));
  assert.ok(registered.some(tool => tool.name === 'send_meme'));
  for (const name of ['generate_image', 'edit_image']) {
    const definition = toolDefinitions.find(tool => tool.name === name);
    const tool = registered.find(tool => tool.name === name);
    const args = { prompt: '画一只猫', ...(name === 'edit_image' ? { image_index: 1 } : {}) };
    assert.equal(tool.parameters.required.includes('output_format'), false);
    assert.deepEqual(validateArgs(definition.parameters, args), []);
    assert.deepEqual(validateArgs(definition.parameters, { ...args, output_format: 'gif' }), []);
    assert.notDeepEqual(validateArgs(definition.parameters, { ...args, output_format: 1 }), []);
  }
});

test('reply management schemas accept atomic group defaults and exceptions without identity fields', () => {
  const definition = toolDefinitions.find(tool => tool.name === 'update_reply_settings');
  const args = { version: 'current', updates: [
    { scope: 'group_defaults', mode: 'voice', voice: '御姐' },
    { scope: 'group', group_ids: ['456'], mode: 'text' },
    { scope: 'private', prompt: '简短回答', prompt_action: 'append' }
  ] };
  assert.deepEqual(validateArgs(definition.parameters, args), []);
  assert.notDeepEqual(validateArgs(definition.parameters, { ...args, updates: [{ scope: 'other' }] }), []);
  assert.notDeepEqual(validateArgs(definition.parameters, { ...args, updates: [{ scope: 'private', member_id: '999' }] }), []);
  assert.notDeepEqual(validateArgs(definition.parameters, { updates: args.updates }), []);
});

test('group sending requires an explicit target and body while format remains optional', () => {
  const definition = toolDefinitions.find(tool => tool.name === 'send_group_message');
  const args = { group_id: '456', text: '今晚八点开会。' };
  assert.deepEqual(validateArgs(definition.parameters, args), []);
  assert.deepEqual(validateArgs(definition.parameters, { ...args, mode: 'voice', voice: '御姐' }), []);
  assert.notDeepEqual(validateArgs(definition.parameters, { text: args.text }), []);
  assert.notDeepEqual(validateArgs(definition.parameters, { group_id: args.group_id }), []);
  assert.notDeepEqual(validateArgs(definition.parameters, { ...args, mode: 'image' }), []);
  assert.equal(Object.hasOwn(definition.parameters, 'member_id'), false);
  assert.equal(Object.hasOwn(definition.parameters, 'call_id'), false);
});
