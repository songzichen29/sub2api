import test from 'node:test';
import assert from 'node:assert/strict';
import { canUseBackup, selectModel } from '../src/model-route.mjs';
import { RuntimeConfig } from '../src/runtime-config.mjs';

const config = { model: 'default', web_enabled: true, scene_models: { vision: 'image', analysis: 'reason', ambient: 'light', web: 'search' },
  backup_connection: { model_api_key: 'private', model_base_url: 'https://example.invalid', model: 'backup' } };

test('scene routing preserves the default, prioritizes images and respects disabled vision', () => {
  assert.equal(selectModel(config, {text:'查询余额'}).model, 'default');
  assert.equal(selectModel(config, {text:'分析趋势'}).model, 'reason');
  assert.equal(selectModel(config, {text:'联网搜索'}).model, 'search');
  assert.equal(selectModel(config, {images:[{}],ambient:true}).model, 'image');
  assert.equal(selectModel({...config,image_input_enabled:false}, {images:[{}],ambient:true}).model, 'light');
});
test('only explicit connection failures may use a configured backup and the policy excludes credentials', () => {
  assert.equal(canUseBackup(config, {status:429}), true);
  assert.equal(canUseBackup(config, {cause:{code:'ECONNREFUSED'}}), true);
  assert.equal(canUseBackup(config, {code:'ETIMEDOUT'}), false);
  assert.equal(canUseBackup(config, {status:429}, AbortSignal.abort()), false);
  assert.equal(canUseBackup({}, {status:429}), false);
  assert.equal(new RuntimeConfig(config,'').policy().backup_connection, undefined);
});
