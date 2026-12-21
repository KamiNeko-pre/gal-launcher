const test = require("node:test");
const assert = require("node:assert/strict");
const fs = require("node:fs");
const path = require("node:path");
const { spawnSync } = require("node:child_process");
const vm = require("node:vm");

function readWindowProbeTypeDefinition() {
  const mainSource = fs.readFileSync(path.join(__dirname, "..", "main.cjs"), "utf8");
  const assignment = mainSource.match(/^  const script = (.+);$/m);
  assert.ok(assignment, "readGameWindowState PowerShell script must exist");

  const powershell = vm.runInNewContext(assignment[1], { pid: 4242 });
  const definition = powershell.match(/Add-Type -TypeDefinition '([^']*)';/);
  assert.ok(definition, "PowerShell script must declare its Win32 probe type");
  return definition[1];
}

function readMagpieBridgeTypeDefinition() {
  const script = fs.readFileSync(path.join(__dirname, "invoke-magpie.ps1"), "utf8");
  const definition = script.match(/Add-Type -TypeDefinition @'([\s\S]*?)'@/);
  assert.ok(definition, "Magpie PowerShell bridge must declare its Win32 type");
  return definition[1];
}

test("the production PowerShell game-window probe compiles its C# type", (t) => {
  if (process.platform !== "win32") {
    t.skip("Windows PowerShell is required for this integration regression test");
    return;
  }

  const encodedDefinition = Buffer.from(readWindowProbeTypeDefinition(), "utf8").toString("base64");
  const command = `$ErrorActionPreference='Stop'
try {
  $source=[Text.Encoding]::UTF8.GetString([Convert]::FromBase64String('${encodedDefinition}'))
  Add-Type -TypeDefinition $source -ErrorAction Stop
  'probe-compiled'
} catch {
  [Console]::Error.WriteLine($_.Exception.ToString())
  exit 1
}`;
  const result = spawnSync("powershell.exe", ["-NoProfile", "-NonInteractive", "-Command", command], {
    encoding: "utf8",
    timeout: 10000
  });

  assert.equal(result.status, 0, `${result.stdout}\n${result.stderr}`);
  assert.match(result.stdout, /probe-compiled/);
});

test("the production window probe accepts visible render windows and rejects minimized ones", (t) => {
  if (process.platform !== "win32") {
    t.skip("Windows PowerShell and WinForms are required for this integration regression test");
    return;
  }

  const encodedDefinition = Buffer.from(readWindowProbeTypeDefinition(), "utf8").toString("base64");
  const command = `$ErrorActionPreference='Stop'
$source=[Text.Encoding]::UTF8.GetString([Convert]::FromBase64String('${encodedDefinition}'))
Add-Type -TypeDefinition $source -ErrorAction Stop
Add-Type -AssemblyName System.Windows.Forms
$form=New-Object System.Windows.Forms.Form
$form.Text='Game window probe regression test'
$form.StartPosition='Manual'
$form.Location=New-Object System.Drawing.Point(120,120)
$form.Size=New-Object System.Drawing.Size(480,320)
try {
  $form.Show()
  [System.Windows.Forms.Application]::DoEvents()
  Start-Sleep -Milliseconds 100
  $visible=[W]::FindLargestVisibleWindow([uint32]$PID)
  if ($visible -eq [IntPtr]::Zero) { throw 'visible form was not detected' }
  'visible-window-found'
  $form.WindowState=[System.Windows.Forms.FormWindowState]::Minimized
  [System.Windows.Forms.Application]::DoEvents()
  Start-Sleep -Milliseconds 100
  $minimized=[W]::FindLargestVisibleWindow([uint32]$PID)
  if ($minimized -ne [IntPtr]::Zero) { throw 'minimized form was accepted as a scaling window' }
  'minimized-window-rejected'
} finally { $form.Dispose() }`;
  const result = spawnSync("powershell.exe", ["-NoProfile", "-NonInteractive", "-Command", command], {
    encoding: "utf8",
    timeout: 10000
  });

  assert.equal(result.status, 0, `${result.stdout}\n${result.stderr}`);
  assert.match(result.stdout, /visible-window-found/);
  assert.match(result.stdout, /minimized-window-rejected/);
});

test("the Magpie bridge reads the current process integrity level", (t) => {
  if (process.platform !== "win32") {
    t.skip("Windows PowerShell is required for this integrity regression test");
    return;
  }

  const encodedDefinition = Buffer.from(readMagpieBridgeTypeDefinition(), "utf8").toString("base64");
  const command = `$ErrorActionPreference='Stop'
$source=[Text.Encoding]::UTF8.GetString([Convert]::FromBase64String('${encodedDefinition}'))
Add-Type -TypeDefinition $source -ErrorAction Stop
$level=[MagpieBridge]::GetIntegrityLevel($PID)
if ($level -lt 4096) { throw "unexpected process integrity level: $level" }
"integrity-level=$level"`;
  const result = spawnSync("powershell.exe", ["-NoProfile", "-NonInteractive", "-Command", command], {
    encoding: "utf8",
    timeout: 10000,
    windowsHide: true
  });

  assert.equal(result.status, 0, `${result.stdout}\n${result.stderr}`);
  assert.match(result.stdout, /integrity-level=\d+/);
});
