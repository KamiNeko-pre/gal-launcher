const test=require('node:test'),assert=require('node:assert/strict'),fs=require('node:fs'),vm=require('node:vm'),ts=require('typescript');
function classify(code){
 const source=fs.readFileSync(require.resolve('../main.cjs'),'utf8'),ast=ts.createSourceFile('main.cjs',source,ts.ScriptTarget.Latest,true,ts.ScriptKind.JS);let owner;
 function visit(n){if(ts.isTryStatement(n)&&n.tryBlock.getText(ast).includes('localePlan = prepareLocaleEmulator(localeGame)'))owner=n;ts.forEachChild(n,visit);}visit(ast);assert.ok(owner);
 const c=vm.createContext({localeGame:{},prepareLocaleEmulator:()=>{if(code)throw {code,message:'technical detail'};return null;}});
 return vm.runInContext(`(()=>{let localePlan;${owner.getText(ast)}})()`,c);
}
test('locale recovery chooses the actual tool, architecture or file failure action',()=>{
 for(const code of ['missing-tool-path','invalid-tool-path','tool-not-found','missing-tool-dependency'])assert.equal(classify(code).recovery,'select-locale-tool');
 for(const code of ['unsupported-target-type','unsupported-architecture'])assert.equal(classify(code).recovery,'launch-without-locale');
 for(const code of ['target-not-readable','invalid-pe','filesystem-error'])assert.equal(classify(code).recovery,'select-launch-file');
 assert.equal(classify(null),undefined);
});
