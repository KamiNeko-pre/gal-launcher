const test=require('node:test'),assert=require('node:assert/strict'),fs=require('node:fs'),vm=require('node:vm'),ts=require('typescript');
function harness(api){
const text=fs.readFileSync(require.resolve('../../src/useLibrary.ts'),'utf8'),ast=ts.createSourceFile('x.ts',text,ts.ScriptTarget.Latest,true),parts=[];
function visit(n){if(ts.isFunctionDeclaration(n)&&['findCovers','retryCoverSearch','cancelCoverSearch','chooseLocalCover','reportFailure'].includes(n.name?.text))parts.push(n.getText(ast));ts.forEachChild(n,visit);}visit(ast);
const c=vm.createContext({Date,Error,validateLocalImage:async()=>{},window:{galLauncher:api},providerSettings:{},DEFAULT_PROVIDERS:[],providerSearchPlan:()=>({blocked:false}),games:[{id:'a',title:'A',backgroundPath:'original'},{id:'b',title:'B'}],coverPickerGameId:'a',coverRequestRef:{current:0},isCurrentCoverSearchRequest:(a,b)=>a===b,formatIpcError:e=>e.message,nowIso:()=> 'updated',operationFailure:null,
setOperationFailure:v=>c.operationFailure=v,setIsFindingCovers:v=>c.busy=v,setCoverSearchStartedAt:v=>c.started=v,setCoverCandidates:v=>c.candidates=v,setCoverPickerGameId:v=>c.coverPickerGameId=v,setCoverSearchError:v=>c.error=v,setIsCoverPickerOpen:v=>c.open=v,setNotice:v=>c.notice=v,setGames:v=>c.games=v(c.games)});
vm.runInContext(ts.transpileModule(parts.join('\n'),{compilerOptions:{target:ts.ScriptTarget.ES2022}}).outputText,c);return c;
}
test('empty search has local replacement and a fresh-cache retry; valid results remain intact',async()=>{
let options;const h=harness({findCoverCandidates:async(g,o)=>{options=o;return [];},pickImage:async()=>null});await h.findCovers(h.games[0]);assert.equal(typeof h.chooseLocalCover,'function');assert.equal(typeof h.retryCoverSearch,'function');await h.retryCoverSearch();assert.equal(options.forceRefresh,true);assert.equal(h.games[0].backgroundPath,'original');
const candidate={id:'ok',path:'valid'};h.window.galLauncher.findCoverCandidates=async()=>[candidate];await h.retryCoverSearch();assert.equal(h.candidates[0],candidate);
});
test('disabled image sources are explained without claiming a network failure or sending requests',async()=>{
let calls=0;const h=harness({findCoverCandidates:async()=>{calls++;return [];}});h.providerSearchPlan=()=>({blocked:true});await h.findCovers(h.games[0]);assert.equal(calls,0);assert.match(h.error,/图片来源.*关闭/);assert.equal(h.busy,false);
});
test('cancel stops waiting and ignores late success or failure',async()=>{
for(const rejected of [false,true]){let finish;const h=harness({findCoverCandidates:()=>new Promise((r,j)=>finish=rejected?j:r)});const pending=h.findCovers(h.games[0]);assert.equal(typeof h.cancelCoverSearch,'function');h.cancelCoverSearch();finish(rejected?Error('timeout'):['late']);await pending;assert.equal(h.busy,false);assert.equal(h.open,false);assert.equal(h.operationFailure,null);assert.equal(h.candidates.length,0);}
});
test('local fallback preserves cancel, binds to original game and does not revive deleted games',async()=>{
let finish;const h=harness({pickImage:()=>new Promise(r=>finish=r)});assert.equal(typeof h.chooseLocalCover,'function');const pending=h.chooseLocalCover();h.coverPickerGameId='b';finish('chosen');await pending;assert.equal(h.games[0].backgroundPath,'chosen');assert.equal(h.games[1].backgroundPath,undefined);
h.coverPickerGameId='a';h.window.galLauncher.pickImage=async()=>null;await h.chooseLocalCover();assert.equal(h.games[0].backgroundPath,'chosen');
h.window.galLauncher.pickImage=async()=>{h.games=h.games.filter(g=>g.id!=='a');return 'unused';};await h.chooseLocalCover();assert.equal(h.games.length,1);assert.equal(h.games[0].id,'b');
});
