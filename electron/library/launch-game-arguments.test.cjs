const test = require("node:test");
const assert = require("node:assert/strict");
const fs = require("node:fs");
const path = require("node:path");

test("batch launcher escapes cmd metacharacters before environment expansion", () => {
  const source = fs.readFileSync(path.join(__dirname, "launch-game.ps1"), "utf8");
  assert.match(source, /function Escape-CmdArguments/);
  assert.match(source, /Replace\('\^', '\^\^'\)/);
  assert.match(source, /foreach \(\$token in @\('%', '&', '\|', '<', '>', '\(', '\)'\)/);
});
