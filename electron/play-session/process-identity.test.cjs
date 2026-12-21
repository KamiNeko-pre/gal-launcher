const test=require('node:test'),assert=require('node:assert/strict');
const {findRunningSessionPids,readProcessIdentity,getChildPids}=require('./process-tree.cjs');
test('child attribution excludes processes older than the launch, including reused parent PIDs', async () => {
 const notBefore='2026-10-01T09:00:00.000Z';
 const items=[{pid:11,createdAt:'2026-10-01T08:00:00Z'},{pid:12,createdAt:'2026-09-30T23:00:00Z'},{pid:13,createdAt:'2026-10-01T09:00:00Z'},{pid:14,createdAt:'2026-10-01T09:01:00Z'}];
 const fake=(_exe,_args,_opts,cb)=>cb(null,JSON.stringify(items));
 assert.deepEqual(await getChildPids(10,fake,{notBefore}),[13,14]);
 assert.deepEqual(await getChildPids(10,(_e,_a,_o,cb)=>cb(null,''),{notBefore}),[]);
});
test('PID identity must match creation time and an unreadable identity remains unknown',async()=>{
 const createdAt='2026-10-01T00:00:00.0000000Z';
 for(const newer of ['2026-10-01T01:00:00.0000000Z','2026-10-02T00:00:00.0000000Z']) {
 const result=await findRunningSessionPids({trackedPids:[12],trackedIdentities:[{pid:12,createdAt}],baselinePids:{state:'known',pids:[]},monitorRoot:'D:/game',isPidAliveImpl:async()=>({state:'alive',pid:12,createdAt:newer}),runningProcessIdsUnderImpl:async()=>[]});
 assert.deepEqual(result,[]);
 }
 const same=await findRunningSessionPids({trackedPids:[12],trackedIdentities:[{pid:12,createdAt}],isPidAliveImpl:async()=>({state:'alive',pid:12,createdAt})});assert.deepEqual(same,[12]);
 const unknown=await findRunningSessionPids({trackedPids:[12],trackedIdentities:[{pid:12,createdAt}],baselinePids:{state:'known',pids:[]},isPidAliveImpl:async()=>({state:'unknown',pid:12}),runningProcessIdsUnderImpl:async()=>[]});assert.equal(unknown,null);
});
test('identity reader distinguishes absent, failed and valid CIM results',async()=>{
 const execute=(error,stdout)=>(_exe,_args,_opts,cb)=>cb(error,stdout);
 assert.equal((await readProcessIdentity(12,{execFileImpl:execute(null,'')})).state,'dead');
 assert.equal((await readProcessIdentity(12,{execFileImpl:execute(new Error('denied'),undefined)})).state,'unknown');
 assert.equal((await readProcessIdentity(12,{execFileImpl:execute(null,JSON.stringify({pid:12,createdAt:'2026-10-01T00:00:00Z'}))})).state,'alive');
});
