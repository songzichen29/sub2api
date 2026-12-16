export function selectModel(config, input) {
  const text = input.text || '';
  const scene = (() => {
    if (input.images?.length && config.image_input_enabled !== false) return 'vision';
    if (input.proactive || input.ambient) return 'ambient';
    if (config.web_enabled && /联网|上网|搜一下|搜索|查官网|查新闻/u.test(text)) return 'web';
    if (/分析|对比|趋势|诊断|统计报表/u.test(text)) return 'analysis';
    if (/查询|余额|用量|额度|签到|抽奖|订阅|排行榜|充值记录/u.test(text)) return 'query';
    return 'chat';
  })();
  return { ...config, scene, model: config.scene_models?.[scene] || config.model };
}

// 仅接受连接建立失败或网关在受理前明确拒绝的请求。超时、断流和未知终态均不可重放。
export function canUseBackup(config, error, signal) {
  return Boolean(config.backup_connection && !signal?.aborted &&
    (['ECONNREFUSED', 'ENOTFOUND', 'EAI_AGAIN'].includes(error.code ?? error.cause?.code) ||
      [401, 403, 429].includes(error.status)));
}
