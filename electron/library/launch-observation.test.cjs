const test=require('node:test'),assert=require('node:assert/strict');
const launch=require('./windows-launch.cjs');
const {selectSessionProcesses}=require('../play-session/session-processes.cjs');
const createdAt='2026-10-06T00:00:01.0000000Z';
function options(table,owner=async()=>[]){return {getChildPidsImpl:async()=>[],isPidAliveImpl:async pid=>({state:'alive',pid}),readProcessTableImpl:async()=>table,windowOwnerPidsImpl:owner};}
test('creation identity survives exit while window ownership is queried',async()=>{
 assert.equal(typeof launch.confirmLaunchObservation,'function');let exited=false;
 const observation=await launch.confirmLaunchObservation({processId:20,exited:false},{monitorRoot:'D:\\game',notBefore:'2026-10-06T00:00:00Z'},options([{pid:20,parentPid:10,createdAt}],async()=>{exited=true;return [];}));
 assert.ok(exited);assert.deepEqual(observation.pids,[20]);assert.equal(observation.identities[0].createdAt,createdAt);
 const ended=selectSessionProcesses(observation.identities,[]);assert.equal(ended.state,'known');assert.deepEqual(ended.pids,[]);
});
test('unavailable or missing creation evidence cannot initialise a permanently frozen session',async()=>{
 assert.equal(typeof launch.confirmLaunchObservation,'function');
 for(const table of [null,[],[{pid:20,parentPid:10,createdAt:'2026-10-05T00:00:00.0000000Z'}]])await assert.rejects(launch.confirmLaunchObservation({processId:20,exited:false},{monitorRoot:'D:\\game',notBefore:'2026-10-06T00:00:00Z'},options(table)),e=>e.launchState==='unconfirmed');
});
test('window owner lifetime still excludes a lingering wrapper and PID reuse is rejected',async()=>{
 assert.equal(typeof launch.confirmLaunchObservation,'function');
 const opts=options([{pid:20,parentPid:10,createdAt},{pid:21,parentPid:20,createdAt}],async()=>[21]);opts.getChildPidsImpl=async pid=>pid===20?[21]:[];
 const observation=await launch.confirmLaunchObservation({processId:20,exited:false},{monitorRoot:'D:\\game'},opts);
 assert.deepEqual(observation.pids,[21]);assert.deepEqual(observation.identities.map(p=>p.pid),[21]);
 assert.deepEqual(selectSessionProcesses(observation.identities,[{pid:20,parentPid:10,createdAt}]).pids,[]);
 assert.deepEqual(selectSessionProcesses(observation.identities,[{pid:21,parentPid:20,createdAt:'2026-10-06T00:01:00.0000000Z'},{pid:22,parentPid:21,createdAt:'2026-10-06T00:01:01.0000000Z'}]).pids,[]);
});
test('a detached later child is still attributed through the captured historical parent',async()=>{
 assert.equal(typeof launch.confirmLaunchObservation,'function');const observation=await launch.confirmLaunchObservation({processId:20,exited:false},{monitorRoot:'D:\\game'},options([{pid:20,parentPid:10,createdAt}]));
 assert.deepEqual(selectSessionProcesses(observation.identities,[{pid:21,parentPid:20,createdAt:'2026-10-06T00:00:02.0000000Z'}]).pids,[21]);
});
test('a vanished wrapper does not discard a positively identified live child',async()=>{
 const opts=options([{pid:21,parentPid:20,createdAt}],async()=>[21]);opts.getChildPidsImpl=async pid=>pid===20?[21]:[];
 const observation=await launch.confirmLaunchObservation({processId:20,exited:false},{monitorRoot:'D:\\game'},opts);
 assert.deepEqual(observation.pids,[21]);assert.deepEqual(observation.identities.map(row=>row.pid),[21]);
});
