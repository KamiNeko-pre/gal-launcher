const test=require('node:test'),assert=require('node:assert/strict'),fs=require('node:fs'),vm=require('node:vm'),ts=require('typescript');
test('ISO volume listing is scoped directly to the requested disk image',()=>{
 const source=fs.readFileSync(require.resolve('./iso-mount.ps1'),'utf8');assert.match(source,/\$image\s*\|\s*Get-Volume/);assert.doesNotMatch(source,/\$image\s*\|\s*Get-Disk\b/);assert.doesNotMatch(source,/Get-Partition\s+-DiskNumber/);
});
test('live and uncertain launch leases cannot be released by UI or app shutdown',()=>{
 const policy=require('./iso-release-policy.cjs');
 const active=[{isoLeaseId:'live',completion:null},{isoLeaseId:'ended',completion:{durationSeconds:1}}];
 assert.equal(policy.isoReleaseBlockReason('live',active,new Set()),'game-running');
 assert.equal(policy.isoReleaseBlockReason('uncertain',[],new Set(['uncertain'])),'launch-unconfirmed');
 assert.equal(policy.isoReleaseBlockReason('ended',active,new Set()),null);assert.equal(policy.isoReleaseBlockReason('dialog',active,new Set()),null);
});
test('an ISO is protected before dispatching a launch, until session ownership takes over',async()=>{
 const source=fs.readFileSync(require.resolve('../main.cjs'),'utf8');
 const ast=ts.createSourceFile('main.cjs',source,ts.ScriptTarget.Latest,true,ts.ScriptKind.JS),functions=[];
 function visit(n){if(ts.isFunctionDeclaration(n)&&['beginLaunchAttempt','releaseIsoLease'].includes(n.name?.text))functions.push(n.getText(ast));ts.forEachChild(n,visit);}visit(ast);
 assert.equal(functions.length,2);let releases=0;
 const c=vm.createContext({resolved:{leaseId:'L'},quitCleanupStarted:false,launchMayBeRunning:false,uncertainIsoLeases:new Set(),activePlaySessions:new Map(),isoReleaseBlockReason:require('./iso-release-policy.cjs').isoReleaseBlockReason,
 isoReleaseRetryManager:{release:async()=>{releases++;return {released:true};}},mainWindow:null});vm.runInContext(functions.join('\n'),c);
 assert.equal(c.beginLaunchAttempt(),true);assert.equal(c.launchMayBeRunning,true);assert.equal((await c.releaseIsoLease('L')).blocked,true);assert.equal(releases,0);
 c.activePlaySessions.set('s',{isoLeaseId:'L',completion:null});c.uncertainIsoLeases.delete('L');assert.equal((await c.releaseIsoLease('L')).blocked,true);assert.equal(releases,0);
 c.activePlaySessions.delete('s');await c.releaseIsoLease('L');assert.equal(releases,1);
 c.quitCleanupStarted=true;assert.equal(c.beginLaunchAttempt(),false);
 assert.match(source,/sessionStarted = true;\s*if \(resolved\.leaseId\) uncertainIsoLeases\.delete\(resolved\.leaseId\)/);
 assert.match(source,/if \(!sessionStarted && resolved\.leaseId && !launchMayBeRunning\)\s*\{\s*uncertainIsoLeases\.delete/);
});
