function needsAdminMagpieChoice(probe) {
  return !probe || !["none", "compatible"].includes(probe.state);
}

function buildAdminMagpieConflictDialog(probe) {
  const activeScaling = probe?.activeScaling === true;
  const reason = String(probe?.reason || "Magpie 当前实例无法与管理员游戏联动");
  const message = activeScaling
    ? `${reason}。Magpie 正在缩放其他窗口，不能重启它。可以本次不启用超分，或取消启动。`
    : `${reason}。请选择如何处理这次启动。`
      + "\n\n“本次不超分”只对当前启动有效，不会更改游戏保存的设置。";
  return {
    message,
    buttons: activeScaling
      ? ["本次不超分", "取消启动"]
      : ["重启 Magpie 并启动", "本次不超分", "取消启动"],
    cancelId: activeScaling ? 1 : 2,
    defaultId: activeScaling ? 1 : 2
  };
}

function resolveAdminMagpieChoice(probe, response) {
  if (!needsAdminMagpieChoice(probe)) return "integrated";
  const dialog = buildAdminMagpieConflictDialog(probe);
  if (dialog.buttons.length === 3) {
    if (response === 0) return "restart";
    if (response === 1) return "skip";
    return "cancel";
  }
  return response === 0 ? "skip" : "cancel";
}

module.exports = { needsAdminMagpieChoice, buildAdminMagpieConflictDialog, resolveAdminMagpieChoice };
