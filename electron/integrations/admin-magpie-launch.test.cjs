const test = require("node:test");
const assert = require("node:assert/strict");
const fs = require("node:fs");
const path = require("node:path");

const scriptPath = path.join(__dirname, "admin-magpie-launch.ps1");
const launcher = () => fs.readFileSync(scriptPath, "utf8");

test("admin plus Magpie asks Windows for elevation exactly once and reports UAC cancellation", () => {
  const source = launcher();
  const runAsCalls = source.match(/Start-Process[\s\S]{0,180}-Verb\s+RunAs/gi) || [];
  assert.equal(runAsCalls.length, 1, "only the outer process should request UAC elevation");
  assert.match(source, /if\s*\(!\$Elevated\)[\s\S]*?Start-Process[\s\S]*?-Verb\s+RunAs/);
  assert.match(source, /\$launchState\s*=\s*Invoke-ElevatedLaunch/);
  assert.match(source, /NativeErrorCode\s*-eq\s*1223|\.NativeErrorCode\s*-eq\s*1223/);
  assert.match(source, /nativeCode\s*=\s*1223/);
  assert.match(source, /runAsAdministrator\s*=\s*\$false/);
  assert.doesNotMatch(source, /\.Verb\s*=\s*['"]runas/i);
});

test("elevated launch delegates supported EXE, BAT, CMD, and LNK semantics to launch-game helper", () => {
  const source = launcher();
  assert.match(source, /launch-game\.ps1/);
  const launchHelper = fs.readFileSync(path.join(__dirname, "..", "library", "launch-game.ps1"), "utf8");
  assert.match(launchHelper, /@\('\.exe',\s*'\.bat',\s*'\.cmd',\s*'\.lnk'\)/i);
  assert.match(launchHelper, /if \(\$extension -in @\('\.bat', '\.cmd'\)\)/i);
  assert.match(launchHelper, /GAL_LAUNCH_FILE/);
  assert.match(launchHelper, /GAL_LAUNCH_ARGS/);
  assert.match(launchHelper, /\$start\.FileName = \$file/);
  assert.match(source, /launchPlan\.filePath/);
  assert.match(source, /launchPlan\.workingDirectory/);
  assert.match(source, /\$launchRequest = ConvertTo-CompactJson \$launchPlan/);
  assert.match(launchHelper, /\$start\.Arguments = \[string\]\$request\.arguments/);
  assert.match(source, /RequestBase64/);
  assert.match(source, /WorkingDirectory/);
});

test("a started game remains reportable when its real window or Magpie scaling cannot be verified", () => {
  const source = launcher();
  assert.match(source, /invoke-magpie\.ps1/);
  assert.match(source, /GameProcessId/);
  assert.match(source, /scaled=\(\$null -ne \$scalingResult/);
  assert.match(source, /ok=\$true[\s\S]*?processId=\$reportedProcessId/);
  assert.match(source, /if \(\$response\.scaled\)[\s\S]*?else \{[\s\S]*?\$response\.error = \$scalingError/);
  assert.match(source, /真实游戏窗口|game window|窗口/);
});

test("fullscreen HWNDs are rejected before invoke-magpie while retaining the real window owner PID", () => {
  const source = launcher();
  const modeCheck = source.indexOf("$windowed = !((");
  const bridgeCall = source.indexOf("'-GameProcessId',[string]$gameWindowProcessId");
  assert.ok(modeCheck >= 0, "classify the selected real HWND by its visible bounds and WS_POPUP style");
  assert.ok(bridgeCall > modeCheck, "do not trigger Magpie until after the window-mode check");
  assert.match(source, /\$windowed = !\(\(\$gameWindow\.Width -ge \$monitorBounds\.Width\)[\s\S]*?Style -band 0x80000000L/);
  assert.match(source, /if \(!\$windowed\)[\s\S]*?全屏模式[\s\S]*?else \{[\s\S]*?Get-ResultJson/);
  assert.match(source, /\$reportedProcessId = if \(\$gameWindowProcessId -gt 0\) \{ \$gameWindowProcessId \}/);
});

test("Magpie reuse never becomes owned, and only an owned instance may close after game exit", () => {
  const source = launcher();
  assert.match(source, /ownedMagpieProcessId/);
  assert.match(source, /\$ownedMagpieProcessId = 0/);
  assert.match(source, /if \(!\$running\.matching\.Count\)[\s\S]*?Start-Process[\s\S]*?\$ownedMagpieProcessId = \[int\]\$magpie\.Id/);
  assert.match(source, /function Close-OwnedMagpieWhenUnused\([\s\S]*?if \(\$OwnedMagpieProcessId -le 0\) \{ return \}/);
  assert.match(source, /activeScaling/);
  assert.match(source, /CloseMainWindow/);
  assert.doesNotMatch(source, /Stop-Process\s+-Force/i);
  assert.match(source, /Wait-ForLaunchTreeExit \(\[int\]\$launchState\.rootProcessId\)[\s\S]*?Close-OwnedMagpieWhenUnused/);
  assert.match(source, /catch \{[\s\S]*?Close-OwnedMagpieWhenUnused \$ownedMagpieProcessId[\s\S]*?throw/);
});

test("restarting an incompatible Magpie requires no active scaled window and a graceful exit", () => {
  const source = launcher();
  assert.match(source, /restartIncompatibleMagpie/);
  assert.match(source, /activeScaling/);
  assert.match(source, /正在缩放其他窗口[\s\S]*?throw|throw[\s\S]*?正在缩放其他窗口/);
  assert.match(source, /CloseMainWindow/);
  assert.match(source, /WaitForExit/);
  assert.doesNotMatch(source, /Stop-Process\s+-Force/i);
  assert.match(source, /if \(Get-Process -Id \$process\.Id[\s\S]*?throw/);
  assert.match(source, /\$restartProbe = Get-ResultJson[\s\S]*?activeScaling -ne \$false[\s\S]*?foreach \(\$process in \$running\.matching\)/);
});

test("the outer process emits only the atomic result JSON and the elevated child writes one result file", () => {
  const source = launcher();
  assert.match(source, /ResultFile/);
  assert.match(source, /\[IO\.File\]::Move|Move-Item|Replace/);
  assert.match(source, /function Write-AtomicResult[\s\S]*?ConvertTo-CompactJson \$Value[\s\S]*?\[IO\.File\]::Move\(\$temporaryPath, \$fullPath\)/);
  assert.match(source, /while\s*\([\s\S]*?ResultFile[\s\S]*?Start-Sleep/);
  assert.match(source, /Write-Output|Console\]::WriteLine/);
  assert.match(source, /-Depth\s+8/);
});

test("packaged launch includes the elevated helper beside its PowerShell dependencies", () => {
  const config = JSON.parse(fs.readFileSync(path.join(__dirname, "..", "..", "package.json"), "utf8"));
  const resources = new Map(config.build.extraResources.map(item => [item.to, item.from]));
  assert.equal(resources.get("admin-magpie-launch.ps1"), "electron/integrations/admin-magpie-launch.ps1");
  assert.equal(resources.get("launch-game.ps1"), "electron/library/launch-game.ps1");
  assert.equal(resources.get("invoke-magpie.ps1"), "electron/integrations/invoke-magpie.ps1");
});
