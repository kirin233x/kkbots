// 每一次工具调用都走审批，由应用决定放行、拒绝还是问用户。
export const name = 'kkbots-guard'

export function apply(ctx) {
  ctx.on('tools/pre-execute', async () => ({ kind: 'ask' }))
}
