import test from 'node:test';
import assert from 'node:assert/strict';
import fs from 'node:fs';
import vm from 'node:vm';
import ts from 'typescript';
function validator(mode) {
  class Image {
    naturalWidth=2; naturalHeight=2;
    set src(value) { if (!value || mode==='hang') return; queueMicrotask(()=>mode==='bad'?this.onerror?.():this.onload?.()); }
  }
  const module={exports:{}};
  vm.runInNewContext(ts.transpileModule(fs.readFileSync(new URL('./validate-local-image.ts',import.meta.url),'utf8'),{compilerOptions:{module:ts.ModuleKind.CommonJS}}).outputText,{exports:module.exports,module,require:()=>({resolveImageSource:p=>p}),Image,setTimeout,clearTimeout,Error});
  return module.exports.validateLocalImage;
}
test('browser decoder accepts normal PNG and WebP rather than using nativeImage format support',async()=>{await validator('ok')('valid.png');await validator('ok')('valid.webp');});
test('corrupt/missing images and a hanging read fail before application',async()=>{await assert.rejects(validator('bad')('broken.png'),/图片无法读取/);await assert.rejects(validator('bad')('missing.webp'),/图片无法读取/);await assert.rejects(validator('hang')('remote.png',5),/读取超时/);});
