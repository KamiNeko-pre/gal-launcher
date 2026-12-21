const test=require('node:test'),assert=require('node:assert/strict'),fs=require('node:fs'),vm=require('node:vm'),ts=require('typescript');
test('scan cancellation survives IPC as a structured result and is reconstituted in preload',async()=>{
let handler;const source=fs.readFileSync(require.resolve('../main.cjs'),'utf8'),ast=ts.createSourceFile('main.js',source,ts.ScriptTarget.Latest,true,ts.ScriptKind.JS);
function visit(n){if(ts.isCallExpression(n)&&n.expression.getText(ast)==='ipcMain.handle'&&n.arguments[0]?.text==='library:scanLaunchCandidates')handler=n.arguments[1].getText(ast);ts.forEachChild(n,visit);}visit(ast);
const result=await vm.runInNewContext('('+handler+')',{AbortController,activeLaunchScans:new Map(),scanLaunchCandidatesAsync:async()=>{throw Object.assign(new Error('cancelled'),{code:'cancelled'});}})({sender:{id:1}},'root',{});
assert.equal(result.cancelled,true);
let api;vm.runInNewContext(fs.readFileSync(require.resolve('../preload.cjs'),'utf8'),{process:{env:{}},require:()=>({contextBridge:{exposeInMainWorld:(name,value)=>{if(name==='galLauncher')api=value;}},ipcRenderer:{invoke:async()=>JSON.parse(JSON.stringify(result)),on(){},removeListener(){}}})});
await assert.rejects(api.scanLaunchCandidates('root'),e=>e.code==='cancelled');
});
