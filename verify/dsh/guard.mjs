// dsh 插件：危险命令在执行前改为「要问」，由 ACP 客户端决定放不放。
// 这里的识别只是验证用的简单版本。
export const name = 'kkbots-verify-guard'

export function apply(ctx) {
  ctx.on('tools/pre-execute', async (exec, next) => {
    let args = exec.arguments
    if (typeof args === 'string') {
      try { args = JSON.parse(args) } catch { args = {} }
    }
    if (/\brm |git push|\bsudo /.test(args?.command ?? '')) {
      return { kind: 'ask', reason: '应用要求确认' }
    }
    return next()
  })
}
