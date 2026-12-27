// Deliberately coarse planning assumptions, not measured usage or a dispatch limit.
export function estimateWork(text: string, checks = 0, dependencies = 0, areas = 0) {
  const clean = text.trim();
  const risk = /迁移|回滚|权限|鉴权|跨机|跨仓|部署|并发|支付|migration|rollback|auth(?:orization|entication)?\b|deploy|concurren|payment/i.test(clean);
  const steps = clean.split(/[\n；;。]+/).filter(s => s.trim().length > 2).length;
  if (clean.replace(/\s+/g, "").length < 8 && !checks && !areas) return null;
  const units = Math.max(1, checks, areas, Math.ceil(steps / 2));
  // One iteration includes reading relevant code, a change and a targeted check.
  const rounds = units + dependencies + (risk ? 2 : 0);
  const factor = risk || dependencies ? 3 : 2;
  return { risk, units, rounds, high: rounds * factor };
}
