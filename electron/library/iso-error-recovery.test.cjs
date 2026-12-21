const test=require('node:test'),assert=require('node:assert/strict'),fs=require('node:fs'),vm=require('node:vm');
const {createIsoMountManager}=require('./iso-mount.cjs');
test('ISO permission failure is not reported as a missing image',async()=>{
 const manager=createIsoMountManager({platform:'win32',fsImpl:{existsSync:()=>false,statSync:()=>{throw Object.assign(Error('denied'),{code:'EACCES'});}}});
 await assert.rejects(manager.mountIso('D:\\disc.iso'),e=>e.code==='EACCES');
});
test('ISO filesystem failure is not silently converted to invalid image',async()=>{
 const manager=createIsoMountManager({platform:'win32',fsImpl:{existsSync:()=>true,statSync:()=>{throw Object.assign(Error('disk io'),{code:'EIO'});}}});
 await assert.rejects(manager.mountIso('D:\\disc.iso'),e=>e.code==='EIO');
});
test('ISO launch error result preserves actionable distinctions',()=>{
 const source=fs.readFileSync(require.resolve('../main.cjs'),'utf8');
 const match=source.match(/function isoLaunchFailure\(error\) \{[\s\S]*?\n\}/);assert.ok(match,'launch boundary exposes semantic ISO failure');
 const c=vm.createContext({});vm.runInContext(match[0],c);
 assert.equal(c.isoLaunchFailure({code:'not_found'}).reason,'missing-iso');
 assert.equal(c.isoLaunchFailure({code:'missing_iso_entry'}).reason,'missing-iso-entry');
 assert.equal(c.isoLaunchFailure({code:'EACCES',message:'denied'}).reason,'iso-mount-failed');
 assert.equal(c.isoLaunchFailure({code:'iso_operation_failed',message:'busy'}).details,'busy');
});
test('failed-launch lease cleanup notifies the user when safe release is deferred',async()=>{
 const source=fs.readFileSync(require.resolve('../main.cjs'),'utf8');
 const match=source.match(/function releaseIsoLease\([\s\S]*?\n\}/);assert.ok(match);
 const events=[];const c=vm.createContext({isoReleaseBlockReason:require('./iso-release-policy.cjs').isoReleaseBlockReason,activePlaySessions:new Map(),uncertainIsoLeases:new Set(),isoReleaseRetryManager:{release:async()=>({retryScheduled:true,error:'busy'})},mainWindow:{isDestroyed:()=>false,webContents:{send:(...args)=>events.push(args)}}});
 vm.runInContext(match[0],c);await c.releaseIsoLease('lease');assert.equal(events.length,1);assert.equal(events[0][0],'iso:releasePending');
 events.length=0;c.isoReleaseRetryManager.release=async()=>({released:true});await c.releaseIsoLease('lease');assert.equal(events.length,0);
});
