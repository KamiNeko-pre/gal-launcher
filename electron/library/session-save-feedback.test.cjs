const test=require('node:test'),assert=require('node:assert/strict'),fs=require('node:fs'),vm=require('node:vm'),ts=require('typescript');
function harness(){
 const source=fs.readFileSync(process.env.GAL_SESSION_TEST_SOURCE || require.resolve('../main.cjs'),'utf8'),ast=ts.createSourceFile('main.cjs',source,ts.ScriptTarget.Latest,true,ts.ScriptKind.JS);const fn=ast.statements.find(n=>ts.isFunctionDeclaration(n)&&n.name?.text==='finishPlaySession');assert.ok(fn);
 const current={gameId:'g',sessionId:'s',startedAt:'start',trackPlayTime:true};let stored=[{id:'g',totalPlaySeconds:11,currentSessionId:'s',sessions:[]}],failRead=false,failWrite=false;const events=[],timers=[];
 const c=vm.createContext({process,Error,activePlaySessions:new Map([['s',current]]),freezeSessionCompletion:()=>({endedAt:'end',durationSeconds:7}),readLibrary:()=>{if(failRead)throw Error('EACCES');return structuredClone(stored);},
 clearSessionIfCurrent:g=>g.currentSessionId=null,persistCompletedSession:({games})=>{if(failWrite)throw Error('ENOSPC');stored=structuredClone(games);},writeLibrary(){},journalRemove(){},scheduleMonitorCheck:(_,delay)=>timers.push(delay),
 mainWindow:{isDestroyed:()=>false,webContents:{send:(name,event)=>events.push({name,event})}},console:{error(){}},clearTimeout(){},clearInterval(){}});
 vm.runInContext(fn.getText(ast),c);return {c,events,timers,stored:()=>stored,failRead:v=>failRead=v,failWrite:v=>failWrite=v};
}
test('session read failure is recoverable and visible, not an unhandled poll failure',()=>{
 const h=harness();h.failRead(true);assert.doesNotThrow(()=>h.c.finishPlaySession('s'));assert.equal(h.events[0].name,'game:sessionSaveFailed');assert.equal(h.c.activePlaySessions.size,1);assert.deepEqual(h.timers,[4000]);
 h.failRead(false);h.c.finishPlaySession('s');assert.equal(h.stored()[0].totalPlaySeconds,18);assert.equal(h.c.activePlaySessions.size,0);
});
test('failed final write retries the same duration and records it exactly once',()=>{
 const h=harness();h.failWrite(true);h.c.finishPlaySession('s');assert.equal(h.events[0].name,'game:sessionSaveFailed');assert.equal(h.stored()[0].totalPlaySeconds,11);
 h.failWrite(false);h.c.finishPlaySession('s');h.c.finishPlaySession('s');assert.equal(h.stored()[0].totalPlaySeconds,18);assert.equal(h.stored()[0].sessions.length,1);assert.equal(h.events.at(-1).name,'game:sessionEnded');
});
