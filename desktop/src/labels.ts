/**
 * targetDisplay 是一个目标的唯一人读写法：区域/环境在前，不透明的 ID 放在
 * 括号里作为稳定的机器键。
 *
 * 它是 Go 侧 report.TargetDisplay 的逐字对应物。这个产品的全部卖点就是并排
 * 扫视环境，同一个目标在报告、归因、泳道和选择器里各写一套——尤其是直接
 * `Object.values(labels).join(" / ")`，因为 Go 按键排序序列化 map，会渲染成
 * 「线上 / 欧洲」，环境排在区域之前，与别处相反——就会让它看起来像好几个
 * 不同的目标。
 */
export function targetDisplay(id: string, labels: Record<string, string>): string {
  const region = labels.region ?? "";
  const env = labels.env ?? "";

  if (region && env) return `${region}/${env}（${id}）`;
  if (region) return `${region}（${id}）`;
  if (env) return `${env}（${id}）`;

  const keys = Object.keys(labels).sort();
  if (keys.length === 0) return id;
  return `${keys.map((k) => `${k}=${labels[k]}`).join(" ")}（${id}）`;
}
