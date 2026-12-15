import test from 'node:test';
import assert from 'node:assert/strict';
import { mkdtempSync,rmSync } from 'node:fs';
import { tmpdir } from 'node:os';
import { join } from 'node:path';
import { Store } from '../src/store.mjs';
import { availableTools, analysisTools } from '../src/tool-definitions.mjs';
import { validateImages,executeCapability } from '../src/capabilities.mjs';

const png={mimeType:'image/png',data:'iVBORw0KGgoAAAANSUhEUgAAACAAAAAgCAIAAAD8GO2jAAAAKElEQVR4nO3NsQ0AAAzCMP5/un0CNkuZ41wybXsHAAAAAAAAAAAAxR4yw/wuPL6QkAAAAABJRU5ErkJggg=='};

test('the model sees only the capabilities allowed in this conversation', () => {
  const c = { private_users: ['789', '790'], analysis: { owner: '789', version: 'v1' },
    web_enabled: true, image_generation_enabled: true, memes_enabled: true, collect_memes: true };
  const owner = { group: false, sender: '789', chat: '789' };
  const group = { ...owner, group: true, chat: '456' };
  assert.ok(analysisTools.every(name => availableTools(c, owner).includes(name)));
  for (const input of [group, { group: false, sender: '790', chat: '790' }]) {
    assert.ok(analysisTools.every(name => !availableTools(c, input).includes(name)));
  }
  assert.ok(analysisTools.every(name => !availableTools({ ...c, analysis: undefined }, owner).includes(name)));
  assert.ok(!availableTools(c, group).includes('send_group_message'));
  assert.ok(availableTools(c, group).includes('web_search'));
  assert.deepEqual(availableTools(c, { ...group, proactive: true }), []);
  c.web_enabled = false;
  c.group_policies = [{ group_id: '456', disable_images: true }];
  assert.ok(!availableTools(c, group).some(name => ['web_search', 'web_fetch', 'send_meme', 'generate_image', 'edit_image'].includes(name)));
  assert.ok(availableTools(c, owner).includes('generate_image'));
});

test('media tool effects bind to the verified sender, persist assets, isolate collections and honor toggles',async t=>{
 const root=mkdtempSync(join(tmpdir(),'qq-tools-')),store=new Store(join(root,'db'),join(root,'raw'));
 t.after(()=>{store.db.close();rmSync(root,{recursive:true,force:true});});
 const c={enabled:true,bot_id:'123',groups:['456','457'],web_enabled:true,memes_enabled:true,collect_memes:true,image_generation_enabled:true};
 const input={bot:'123',sender:'789',chat:'456',message_id:'42',group:true,text:'帮我画一张疯狂水世界启动的图片'};
 const context={input,id:'turn',scope:'123:group:456'},calls=[];
 const deps={config:{snapshot:()=>c},store,siteTool:async body=>{calls.push(body);return body.tool==='search_meme'?{...png,description:'开心'}:{status:'queued'};}};
 assert.equal(validateImages([png]).length,1);assert.throws(()=>validateImages([{...png,mimeType:'image/gif'}]));
 await assert.rejects(executeCapability({name:'generate_image',args:{prompt:'疯狂水世界启动',output_format:'mp4'}},context,deps),/格式/);
 assert.equal(context.generated,undefined);
 assert.equal((await executeCapability({name:'generate_image',args:{prompt:'疯狂水世界启动',group_id:'999',output_format:'gif'}},context,deps)).status,'queued');
 assert.equal(calls[0].output_format,'gif');
 assert.equal(calls[0].group_id,'456');assert.equal(calls[0].member_id,'789');assert.equal(calls[0].message_id,'42');
 await assert.rejects(executeCapability({name:'generate_image',args:{prompt:'第二次'}},context,deps),/不重复/);
 store.cacheImages(context.scope,'42',[png]);
 await executeCapability({name:'collect_meme',args:{image_index:1,tags:'猫猫 开心'}},context,deps);
 assert.ok(store.findMeme(context.scope,'开心'));assert.equal(store.findMeme('123:group:457','开心'),undefined);assert.equal(store.findMeme('123:private:789','开心'),undefined);
 await executeCapability({name:'send_meme',args:{keyword:'开心'}},context,deps);
 assert.equal(calls.length,1,'local collection avoids an external search');assert.equal(store.media('turn')[0].data,png.data);
 await executeCapability({name:'send_meme',args:{keyword:'困'}},context,deps);assert.equal(calls.at(-1).tool,'search_meme');
 c.web_enabled=false;await assert.rejects(executeCapability({name:'web_search',args:{query:'天气'}},context,deps),/关闭/);
 c.memes_enabled=false;await assert.rejects(executeCapability({name:'send_meme',args:{keyword:'开心'}},context,deps),/关闭/);
 c.enabled=false;await assert.rejects(executeCapability({name:'collect_meme',args:{image_index:1,tags:'开心'}},context,deps),/停用/);
});

test('ambient image requests accept natural wording and separate intent from permissions',async()=>{
 const c={enabled:true,bot_id:'123',groups:['456'],image_generation_enabled:true};
 const input={bot:'123',sender:'789',chat:'456',message_id:'42',group:true,ambient:true,text:'给我一张单人房间里穿黄色宽松背心、站在窗边或者地上捡衣服的日常向图'};
 const calls=[],deps={config:{snapshot:()=>c},store:{},siteTool:async body=>{calls.push(body);return {status:'queued'};}};
 const run=text=>executeCapability({name:'generate_image',args:{prompt:'窗边的日常场景'}},{input:{...input,text},id:'turn',scope:'123:group:456'},deps);
 assert.equal((await run(input.text)).status,'queued');
 assert.equal(calls[0].group_id,'456');
 await assert.rejects(run('你有什么生图功能'),/未识别出画图或改图请求/u);
 c.image_generation_enabled=false;
 await assert.rejects(run(input.text),/当前会话的生图功能已关闭/u);
 assert.equal(calls.length,1);
});

test('private tools bind to the allowed sender and reject permission revocation',async()=>{
 const c={enabled:true,bot_id:'123',groups:['456'],private_users:['789'],image_generation_enabled:true};
 const input={bot:'123',sender:'789',chat:'789',message_id:'42',group:false,text:'画一只猫'};
 const calls=[],deps={config:{snapshot:()=>c},store:{},siteTool:async body=>{calls.push(body);return {status:'queued'};}};
 const run=()=>executeCapability({name:'generate_image',args:{prompt:'猫',group_id:'456',member_id:'other'}},{input,id:'turn',scope:'123:private:789'},deps);
 assert.equal((await run()).status,'queued');
 assert.equal(calls[0].group_id,'');assert.equal(calls[0].member_id,'789');
 c.private_users=[];
 await assert.rejects(run(),/本会话已停用/u);
 assert.equal(calls.length,1);
});

test('random meme requests retry two safe theme fallbacks; specific searches stay exact',async t=>{
 const root=mkdtempSync(join(tmpdir(),'qqbot-meme-fallback-')),store=new Store(join(root,'db'),join(root,'raw'));
 t.after(()=>{store.db.close();rmSync(root,{recursive:true,force:true});});
 const c={enabled:true,bot_id:'123',groups:['456'],web_enabled:true,memes_enabled:true,collect_memes:true};
 const input={bot:'123',sender:'789',chat:'456',message_id:'900',group:true,text:'给我随便发一个表情包'};
 const context={input,id:'random-meme',scope:'123:group:456'},calls=[];
 const image={...png,description:'开心'};
 const deps={config:{snapshot:()=>c},store,siteTool:async body=>{
  calls.push(body);
  if(calls.length===1)throw new Error('search temporarily unavailable');
  return image;
 }};
 const result=await executeCapability({name:'send_meme',args:{keyword:'嘲讽笑'}},context,deps);
 assert.equal(result.status,'prepared');
 assert.deepEqual(calls.map(x=>x.keyword),['嘲讽笑','开心']);
 assert.ok(calls.every(x=>x.group_id==='456' && x.member_id==='789' && x.message_id==='900'));
 assert.equal(store.media(context.id)[0].data,png.data);

 const exactCalls=[],exact={...deps,siteTool:async body=>{exactCalls.push(body);throw new Error('not found');}};
 await assert.rejects(executeCapability({name:'send_meme',args:{keyword:'猫猫'}},{...context,id:'exact-meme',input:{...input,text:'发一张猫猫表情包'}},exact),/not found/);
 assert.deepEqual(exactCalls.map(x=>x.keyword),['猫猫']);
});
