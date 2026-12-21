const test=require('node:test');
const assert=require('node:assert/strict');
const {elapsedSecondsSince,mergeAuthoritativePlayState}=require('../play-session/session-state.cjs');
const {mergeIntoRevision}=require('./revision-guard.cjs');
const {mergeLibraryDocumentForSave}=require('./document-merge.cjs');
const {applyPlayTimeAdjustment,displaySecondsFor}=require('./play-time-adjustment.cjs');
const {createLibraryRepository}=require('./repository.cjs');
const fs=require('node:fs'),vm=require('node:vm'),ts=require('typescript');
function mainFunction(name,dependencies) {
 const text=fs.readFileSync(require.resolve('../main.cjs'),'utf8');const ast=ts.createSourceFile('main.cjs',text,ts.ScriptTarget.Latest,true,ts.ScriptKind.JS);
 const declaration=ast.statements.find(n=>ts.isFunctionDeclaration(n)&&n.name?.text===name);
 const context=vm.createContext({Date,console,crypto:require('node:crypto'),process,activePlaySessions:new Map(),...dependencies});vm.runInContext(declaration.getText(ast),context);return context[name];
}
test('migration snapshot survives later writes, and a failed backup keeps the original library',()=>{
 const files=new Map();let fail=false;
 const fsImpl={mkdirSync(){},readFileSync(p){if(!files.has(p)){const e=new Error('absent');e.code='ENOENT';throw e;}return files.get(p)},writeFileSync(p,v){if(fail&&p.includes('.bak'))throw new Error('disk full');files.set(p,v)},renameSync(a,b){files.set(b,files.get(a));files.delete(a)},unlinkSync(p){files.delete(p)}};
 const repo=createLibraryRepository({getUserDataPath:()=> 'C:/review-backup',fsImpl});const target=repo.dataPath();const original=JSON.stringify({version:2,games:[{id:'g'}]});files.set(target,original);
 repo.writeDocument({version:3,games:[{id:'g',title:'first'}]});repo.writeDocument({version:3,games:[{id:'g',title:'second'}]});
 assert.equal(files.get(target+'.pre-v3.bak'),original);const before=files.get(target);fail=true;
 assert.throws(()=>repo.writeDocument({version:3,games:[]}));assert.equal(files.get(target),before);
});
test('main session stores the same known baseline protocol consumed by polling and the journal',()=>{
 let metadata;const baseline={state:'known',pids:[42]};
 const start=mainFunction('startPlaySession',{monitorRootForGame:()=> 'D:/game',normalizeBaseline:require('../play-session/process-tree.cjs').normalizeBaseline,
 readLibrary:()=> [{id:'g'}],readJournal:()=> ({}),persistStartedSession:data=>metadata=data,activePlaySessions:new Map(),scheduleMonitorCheck(){},setInterval:()=>null,journalAdd(){},writeLibrary(){},journalRemove(){}});
 const session=start({id:'g'},'s',new Date().toISOString(),[12],Date.now(),baseline,'D:/game');
 assert.deepEqual(JSON.parse(JSON.stringify(session.baselinePids)),baseline);assert.deepEqual(JSON.parse(JSON.stringify(metadata.baselinePids)),baseline);
});
test('missing recovery evidence never invents offline play time',async()=>{
 const recover=mainFunction('normalizeLibraryForRuntime',{readJournalDiagnosed:()=>({journal:{},damaged:false}),stripTransientInstallationState:g=>({game:g,changed:false}),writeLibrary(){},writeJournal(){},deriveInstallationStatus:()=>null,fs:{},shell:{}});
 for(const ago of [3600000,86400000]) {
 const result=await recover([{id:'g',totalPlaySeconds:300,currentSessionId:'s',currentSessionStartedAt:new Date(Date.now()-ago).toISOString()}]);
 assert.equal(result.games[0].totalPlaySeconds,300);assert.equal(result.games[0].currentSessionId,null);
 }
});
test('real nanoseconds are converted to seconds, including a large uptime anchor',()=>{
 for(const s of [1,60,120]) assert.equal(elapsedSecondsSince(9_000_000_000_000_000_000n,9_000_000_000_000_000_000n+BigInt(s)*1_000_000_000n),s);
 assert.equal(elapsedSecondsSince(10n,0n),0);
});
test('ordinary edits may change launch choices in both directions without changing play state',()=>{
 for(const before of [true,false]) {
 const stored={games:[{id:'g',runAsAdministrator:before,magpieEnabled:before,localeEmulator:{enabled:before},totalPlaySeconds:60}]};
 const incoming={games:[{id:'g',runAsAdministrator:!before,magpieEnabled:!before,localeEmulator:{enabled:!before},totalPlaySeconds:0}]};
 const out=mergeIntoRevision(incoming,stored).games[0];
 assert.equal(out.runAsAdministrator,!before);assert.equal(out.magpieEnabled,!before);assert.equal(out.localeEmulator.enabled,!before);assert.equal(out.totalPlaySeconds,60);
 }
});
test('ordinary saves retain collection preferences omitted by the renderer',()=>{
 const stored={games:[{id:'a'},{id:'b'}],collectionPreferences:{all:{sort:'manual',direction:'asc',gameOrderIds:['b','a']}}};
 const out=mergeLibraryDocumentForSave({games:stored.games},stored);
 assert.equal(out.collectionPreferences.all.sort,'manual');assert.deepEqual(out.collectionPreferences.all.gameOrderIds,['b','a']);
 const changed=mergeLibraryDocumentForSave({...stored,collectionPreferences:{all:{sort:'title',direction:'asc',gameOrderIds:[]}}},stored);
 assert.equal(changed.collectionPreferences.all.sort,'title');
});
test('repeated corrections reach the requested total without rewriting automatic history',()=>{
 let game={id:'g',totalPlaySeconds:7200,sessions:[]};
 for(const target of [18000,21600,3600,0,30,7200]) {
 game=applyPlayTimeAdjustment([game],'g',target).game;
 assert.ok(game);assert.equal(displaySecondsFor(game,0),target);assert.equal(game.totalPlaySeconds,7200);
 }
});
test('stale saves cannot undo the dedicated time correction command',()=>{
 const stored={games:[{id:'g',title:'old',totalPlaySeconds:7200,playTimeAdjustmentSeconds:10800,playTimeAdjustmentUpdatedAt:'2026-10-01'}]};
 const incoming={games:[{id:'g',title:'new',playTimeAdjustmentSeconds:0}]};
 const out=mergeLibraryDocumentForSave(mergeIntoRevision(incoming,stored),stored,{mergePlayState:mergeAuthoritativePlayState});
 assert.equal(out.games[0].title,'new');assert.equal(out.games[0].playTimeAdjustmentSeconds,10800);
});
test('invalid structured JSON blocks writes while valid legacy and empty libraries stay readable',()=>{
 for(const value of [null,{},42,{version:3,games:'broken'},{version:'99',games:[]},{version:3,games:[null]},{version:3,games:[{id:'a'},{id:'a'}]}]) {
 const files=new Map(); const fsImpl={mkdirSync(){},readFileSync(p){if(!files.has(p)){const e=new Error('absent');e.code='ENOENT';throw e;}return files.get(p)},writeFileSync(p,v){files.set(p,v)},renameSync(a,b){files.set(b,files.get(a));files.delete(a)},unlinkSync(p){files.delete(p)}};
 const repo=createLibraryRepository({getUserDataPath:()=> 'C:/review-test',fsImpl});files.set(repo.dataPath(),JSON.stringify(value));
 assert.throws(()=>repo.readDocument());assert.throws(()=>repo.writeDocument({games:[]}));
 }
});
