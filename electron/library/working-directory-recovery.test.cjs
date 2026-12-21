const test=require('node:test'),assert=require('node:assert/strict');
const launch=require('./windows-launch.cjs');
test('missing working directory offers executable parent without changing valid settings',()=>{
 assert.equal(typeof launch.inspectWorkingDirectory,'function');
 const statSync=p=>{if(p==='D:\\old')throw Object.assign(Error('missing'),{code:'ENOENT'});return {isDirectory:()=>true};};
 const result=launch.inspectWorkingDirectory({workingDirectory:'D:\\old',filePath:'D:\\game\\play.exe'},{statSync});
 assert.equal(result.reason,'missing-working-directory');assert.equal(result.suggestedWorkingDirectory,'D:\\game');
 assert.equal(launch.inspectWorkingDirectory({workingDirectory:'D:\\custom',filePath:'D:\\game\\start.cmd'},{statSync}),null);
});
test('permission errors do not trigger automatic directory correction',()=>{
 assert.equal(typeof launch.inspectWorkingDirectory,'function');
 assert.throws(()=>launch.inspectWorkingDirectory({workingDirectory:'D:\\locked',filePath:'D:\\game\\play.exe'},{statSync:()=>{throw Object.assign(Error('denied'),{code:'EACCES'});}}),e=>e.code==='EACCES');
});
