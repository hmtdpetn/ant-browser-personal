import type { StructuredApiEndpointDoc, StructuredApiField } from './structuredApiDocs.types'

const id: StructuredApiField = { name: 'proxyId', type: 'string', required: true, location: 'Path', description: '通过节点列表取得的 ID。' }
function editFields(creating: boolean): StructuredApiField[] {
  return [
    { name: 'proxyName', type: 'string', required: creating, location: 'Body', description: '节点名称。' },
    { name: 'proxyConfig', type: 'string', required: creating, location: 'Body', description: '单条代理 URI 或 Clash 节点 YAML。' },
    { name: 'preferredKernel', type: 'string', required: false, location: 'Body', description: 'auto、xray、sing-box 或 mihomo。' },
    { name: 'groupId', type: 'string', required: false, location: 'Body', description: '已有代理分组 ID，空串表示未分组。' },
  ]
}

type PoolDoc = Pick<StructuredApiEndpointDoc, 'id' | 'label' | 'method' | 'path' | 'purpose' | 'description' | 'fields'>
function endpoint(doc: PoolDoc, body?: object): StructuredApiEndpointDoc {
  return {
    ...doc, parentId: 'api-proxy-gateway',
    notes: ['仅支持本机脚本调用。启用鉴权后请使用已配置的请求头。'],
    requestExample: {
      language: 'bash',
      code: ({ launchBaseUrl, authHeader }) => [
        'curl -X ' + doc.method + ' "' + launchBaseUrl + doc.path + '"',
        '-H "' + authHeader + ': <your-api-key>"',
        ...(body ? ['-H "Content-Type: application/json"', "-d '" + JSON.stringify(body) + "'"] : []),
      ].join(' '),
    },
    responseCodes: [
      { code: doc.id === 'api-proxies-create-detail' ? '201' : '200', description: '请求已处理。测速成功与否以每个节点的 ok 字段为准。' },
      { code: '400 / 415', description: '请求参数或 JSON 格式错误。' },
      { code: '401 / 403', description: '鉴权失败或请求来源不符合本机调用要求。' },
      { code: '404 / 409', description: '资源不存在、记录冲突或节点仍被引用。' },
    ],
  }
}

export const PROXY_POOL_API_ENDPOINT_DOCS: StructuredApiEndpointDoc[] = [
  endpoint({
    id: 'api-proxies-list-detail', label: '列出代理', method: 'GET', path: '/api/proxies',
    purpose: '获取代理 ID、分组和最近测速记录。', description: '返回 count 和 items，省略原始配置、订阅链接及凭据。',
    fields: [{ name: 'groupId', type: 'string', required: false, location: 'Query', description: '仅查询指定分组的直属节点。' }],
  }),
  endpoint({
    id: 'api-proxies-get-detail', label: '查询节点', method: 'GET', path: '/api/proxies/{proxyId}',
    purpose: '读取单个代理的摘要。', description: 'item 中包含 protocol、preferredKernel、lastTestedAt、lastTestOk 和 lastLatencyMs。', fields: [id],
  }),
  endpoint({
    id: 'api-proxies-create-detail', label: '添加节点', method: 'POST', path: '/api/proxies',
    purpose: '新增一个代理节点。', description: '程序分配新的 proxyId。内置直连项不能重复创建。', fields: editFields(true),
  }, { proxyName: '本机测试', proxyConfig: 'socks5://127.0.0.1:1080' }),
  endpoint({
    id: 'api-proxies-update-detail', label: '更新节点', method: 'PUT', path: '/api/proxies/{proxyId}',
    purpose: '更新已指定的字段。', description: '省略的字段保持不变。运行中的出口请通过网关热切换。', fields: [id, ...editFields(false)],
  }, { preferredKernel: 'auto' }),
  endpoint({
    id: 'api-proxies-delete-detail', label: '删除节点', method: 'DELETE', path: '/api/proxies/{proxyId}',
    purpose: '移除没有被引用的节点。', description: '内置直连项和仍被实例或代理链引用的节点返回 409。此操作不删除浏览器实例。', fields: [id],
  }),
  endpoint({
    id: 'api-proxies-speed-detail', label: '后台测速', method: 'POST', path: '/api/proxies/speed-test',
    purpose: '测试单条、多条或整组代理。', description: 'proxyIds 与 groupId 二选一。最多测试 200 项。返回 passed、count、items。已有 API 测速任务时返回 429。',
    fields: [
      { name: 'proxyIds', type: 'string[]', required: false, location: 'Body', description: '一个或多个不同的代理 ID。' },
      { name: 'groupId', type: 'string', required: false, location: 'Body', description: '指定分组的直属代理，跳过直连。' },
      { name: 'concurrency', type: 'number', required: false, location: 'Body', description: '并发数 1 至 10，默认 5。' },
    ],
  }, { proxyIds: ['proxy-id'], concurrency: 2 }),
  endpoint({
    id: 'api-proxies-refresh-detail', label: '刷新已有订阅', method: 'POST', path: '/api/proxy-subscriptions/{sourceId}/refresh',
    purpose: '用已保存的订阅更新同名节点。', description: '发送空 JSON 对象。保留节点 ID 和内核偏好，跳过新名称，保留未匹配的旧记录。需要完整同步时使用桌面端。',
    fields: [{ name: 'sourceId', type: 'string', required: true, location: 'Path', description: '从代理摘要取得的已保存订阅 ID。' }],
  }, {}),
]
