import { useEffect, useState } from 'react'
import { local, problem, type Scope } from '../../personal/api'
import { Download, ExternalLink, FolderOpen, History, Power, Puzzle, RefreshCw, RotateCw, Search, Settings, Trash2, Users } from 'lucide-react'
import { Badge, Button, Card, Input } from '../../../shared/components'
import type { BrowserExtension, BrowserExtensionLookupResult, BrowserProxy } from '../types'
import { extensionStoreURL, formatExtensionSource, formatExtensionTime, getExtensionManifestMeta, getProxySpeedState } from './extensionManagementUtils'

export function ProxyStatePill({ useProxy, proxy }: { useProxy: boolean; proxy?: BrowserProxy }) {
  if (!useProxy) {
    return <span className="rounded-full bg-[var(--color-bg-muted)] px-2 py-0.5 text-xs text-[var(--color-text-muted)]">直连下载</span>
  }
  if (!proxy) {
    return <span className="rounded-full bg-red-50 px-2 py-0.5 text-xs text-red-600">代理未选择</span>
  }
  const state = getProxySpeedState(proxy)
  const status = state?.ok ? `${state.latencyMs}ms` : state ? '不可用' : '未测试'
  return (
    <span className="rounded-full bg-green-50 px-2 py-0.5 text-xs text-green-700">
      使用代理：{proxy.proxyName || proxy.proxyId} · {status}
    </span>
  )
}


export interface ExtensionManagementHeaderProps {
  proxyButtonText: string
  loading: boolean
  importing: 'none' | 'file' | 'directory'
  downloadDirectoryLoading: boolean
  onOpenProxy: () => void
  onOpenHistory: () => void
  onImportFile: () => void
  onImportDirectory: () => void
  onOpenDownloadDirectory: () => void
  onRefresh: () => void
}

export function ExtensionManagementHeader({
  proxyButtonText,
  loading,
  importing,
  downloadDirectoryLoading,
  onOpenProxy,
  onOpenHistory,
  onImportFile,
  onImportDirectory,
  onOpenDownloadDirectory,
  onRefresh,
}: ExtensionManagementHeaderProps) {
  return (
    <div className="flex items-center justify-between gap-3">
      <h1 className="text-xl font-semibold text-[var(--color-text-primary)]">插件包管理</h1>
      <div className="flex gap-2">
        <Button size="sm" variant="secondary" onClick={onOpenProxy}>
          <Settings className="h-4 w-4" />
          {proxyButtonText}
        </Button>
        <Button size="sm" variant="secondary" onClick={onOpenHistory}>
          <History className="h-4 w-4" />
          历史
        </Button>
        <Button size="sm" variant="secondary" onClick={onImportFile} loading={importing === 'file'}>
          <Download className="h-4 w-4" />
          导入包
        </Button>
        <Button size="sm" variant="secondary" onClick={onImportDirectory} loading={importing === 'directory'}>
          <Download className="h-4 w-4" />
          导入目录
        </Button>
        <Button size="sm" variant="secondary" onClick={onOpenDownloadDirectory} loading={downloadDirectoryLoading}>
          <FolderOpen className="h-4 w-4" />
          下载目录安装
        </Button>
        <Button size="sm" variant="secondary" onClick={onRefresh} loading={loading}>
          <RefreshCw className="h-4 w-4" />
          刷新
        </Button>
      </div>
    </div>
  )
}

export interface ExtensionInstallCardProps {
  query: string
  lookup: BrowserExtensionLookupResult | null
  querying: boolean
  installing: boolean
  useProxy: boolean
  selectedProxy?: BrowserProxy
  installedIds: Set<string>
  lastLookupProxyLabel: string
  onQueryChange: (value: string) => void
  onLookup: () => void
  onOpenWebStoreQuery: () => void
  onOpenManualInstall: () => void
  onOpenProxy: () => void
  onInstall: () => void
}

export function ExtensionInstallCard({
  query,
  lookup,
  querying,
  installing,
  useProxy,
  selectedProxy,
  installedIds,
  lastLookupProxyLabel,
  onQueryChange,
  onLookup,
  onOpenWebStoreQuery,
  onOpenManualInstall,
  onOpenProxy,
  onInstall,
}: ExtensionInstallCardProps) {
  return (
    <Card>
      <div className="flex flex-col gap-3 md:flex-row">
        <Input
          value={query}
          onChange={(event) => onQueryChange(event.target.value)}
          onKeyDown={(event) => {
            if (event.key === 'Enter') onLookup()
          }}
          placeholder="Chrome Web Store 链接或 32 位插件 ID"
          className="flex-1"
        />
        <Button type="button" variant="secondary" onClick={onLookup} loading={querying}>
          <Search className="h-4 w-4" />
          查询
        </Button>
        <Button type="button" variant="secondary" onClick={onOpenWebStoreQuery}>
          <ExternalLink className="h-4 w-4" />
          网页查询
        </Button>
        <Button type="button" variant="secondary" onClick={onOpenManualInstall}>
          <Download className="h-4 w-4" />
          手动安装
        </Button>
      </div>

      <div className="mt-3 flex flex-wrap items-center gap-2">
        <ProxyStatePill useProxy={useProxy} proxy={selectedProxy} />
        <Button type="button" size="sm" variant="ghost" onClick={onOpenProxy}>
          切换代理
        </Button>
      </div>

      {lookup ? (
        <div className="mt-3 flex flex-col gap-3 rounded-xl border border-[var(--color-border-default)] bg-[var(--color-bg-muted)] p-3 md:flex-row md:items-center md:justify-between">
          <div className="min-w-0">
            <div className="flex flex-wrap items-center gap-2 font-medium text-[var(--color-text-primary)]">
              <span>{lookup.name || lookup.extensionId}</span>
              {lookup.version ? <span className="text-xs font-normal text-[var(--color-text-muted)]">v{lookup.version}</span> : null}
            </div>
            <div className="mt-1 break-all font-mono text-xs text-[var(--color-text-muted)]">{lookup.extensionId}</div>
            {lastLookupProxyLabel ? <div className="mt-1 text-xs text-[var(--color-text-muted)]">本次查询：{lastLookupProxyLabel}</div> : null}
            {lookup.description ? <div className="mt-1 line-clamp-2 text-xs text-[var(--color-text-muted)]">{lookup.description}</div> : null}
            {lookup.message ? <div className="mt-1 text-xs text-[var(--color-text-muted)]">{lookup.message}</div> : null}
          </div>
          <div className="flex shrink-0 gap-2">
            {lookup.storeUrl ? (
              <Button type="button" size="sm" variant="secondary" onClick={() => window.open(lookup.storeUrl, '_blank')}>
                <ExternalLink className="h-4 w-4" />
                商店页
              </Button>
            ) : null}
            <Button
              type="button"
              size="sm"
              onClick={onInstall}
              loading={installing}
              disabled={!lookup.installable || installedIds.has(lookup.extensionId)}
            >
              <Download className="h-4 w-4" />
              {installedIds.has(lookup.extensionId) ? '已安装' : '安装'}
            </Button>
            <Button type="button" size="sm" variant="secondary" onClick={onOpenManualInstall}>
              手动安装
            </Button>
          </div>
        </div>
      ) : null}
    </Card>
  )
}

export interface InstalledExtensionsListProps {
  items: BrowserExtension[]
  busyId: string
  busyAction: 'toggle' | 'delete' | ''
  updatingId: string
  onRestrictProfiles: (item: BrowserExtension) => void
  onUpdate: (item: BrowserExtension) => void
  onToggle: (item: BrowserExtension) => void
  onDelete: (item: BrowserExtension) => void
}

export function InstalledExtensionsList({ items, busyId, busyAction, updatingId, onRestrictProfiles, onUpdate, onToggle, onDelete }: InstalledExtensionsListProps) {
  const [scopes, setScopes] = useState<Scope[]>([])
  const [keyword,setKeyword] = useState('')
  const [status,setStatus] = useState('')
  useEffect(() => {
    let current=true
    if (items.length) local().PersonalExtensionScopes().then(list => {if(current)setScopes(list || [])}).catch(problem)
    return () => {current=false}
  }, [items])
  const visible=items.filter(item => (!status || item.enabled===(status==='on')) && (item.name+' '+item.extensionId).toLowerCase().includes(keyword.toLowerCase().trim()))
  return (
    <Card>
      <div className="ps-bar mb-3">
        <div className="text-sm font-medium text-[var(--color-text-primary)]">已安装插件（{visible.length} / {items.length}）</div>
        <div className="ps-actions">
          <input className="ps-input" style={{width:190}} placeholder="搜索名称或插件 ID" value={keyword} onChange={e=>setKeyword(e.target.value)}/>
          <select className="ps-input" style={{width:110}} aria-label="启用状态" value={status} onChange={e=>setStatus(e.target.value)}>
            <option value="">全部状态</option><option value="on">已启用</option><option value="off">已停用</option>
          </select>
        </div>
      </div>
      <div className="space-y-2">
        {visible.map((item) => (
          <InstalledExtensionCard
            scope={scopes.find(s=>s.extensionId===item.extensionId)}
            key={item.extensionId}
            item={item}
            busy={busyId === item.extensionId}
            busyAction={busyId === item.extensionId ? busyAction : ''}
            updating={updatingId === item.extensionId}
            onRestrictProfiles={onRestrictProfiles}
            onUpdate={onUpdate}
            onToggle={onToggle}
            onDelete={onDelete}
          />
        ))}

        {visible.length === 0 ? (
          <div className="rounded-xl border border-dashed border-[var(--color-border-default)] bg-[var(--color-bg-muted)] px-4 py-8 text-center text-sm text-[var(--color-text-muted)]">
            {items.length?'无符合条件的插件':'暂无插件，请先通过上方入口安装。'}
          </div>
        ) : null}
      </div>
    </Card>
  )
}

export interface InstalledExtensionCardProps {
  scope?: Scope
  item: BrowserExtension
  busy: boolean
  busyAction: 'toggle' | 'delete' | ''
  updating: boolean
  onRestrictProfiles: (item: BrowserExtension) => void
  onUpdate: (item: BrowserExtension) => void
  onToggle: (item: BrowserExtension) => void
  onDelete: (item: BrowserExtension) => void
}

export function InstalledExtensionCard({ item, scope, busy, busyAction, updating, onRestrictProfiles, onUpdate, onToggle, onDelete }: InstalledExtensionCardProps) {
  const meta = getExtensionManifestMeta(item)
  const storeUrl = extensionStoreURL(item)
  const actionButtonClass = 'min-w-[72px] will-change-transform hover:-translate-y-0.5 active:translate-y-0 active:scale-[0.98]'
  return (
    <div className="rounded-xl border border-[var(--color-border-default)] bg-[var(--color-bg-surface)] p-3 shadow-[var(--shadow-xs)]">
      <div className="flex flex-col gap-3 md:flex-row md:items-start md:justify-between">
        <div className="flex min-w-0 gap-3">
          <div className="flex h-12 w-12 shrink-0 items-center justify-center overflow-hidden rounded-xl border border-[var(--color-border-default)] bg-[var(--color-bg-muted)]">
            {item.iconDataUrl ? (
              <img src={item.iconDataUrl} alt="" className="h-9 w-9 object-contain" />
            ) : (
              <Puzzle className="h-6 w-6 text-[var(--color-text-muted)]" />
            )}
          </div>
          <div className="min-w-0">
            <div className="flex flex-wrap items-center gap-2">
              <span className="font-medium text-[var(--color-text-primary)]">{item.name || item.extensionId}</span>
              <Badge variant={item.enabled ? 'success' : 'error'} size="sm" dot>
                {item.enabled ? '已启用' : '已停用'}
              </Badge>
              {scope && <span className="ps-badge">{{all:'全部',only:'仅指定',except:'排除指定',legacy:'沿用原设置'}[scope.mode]} · 已分配 {scope.assigned.length} 个</span>}
              {item.version ? <span className="text-xs text-[var(--color-text-muted)]">v{item.version}</span> : null}
              {meta.manifestVersion ? <span className="text-xs text-[var(--color-text-muted)]">MV{meta.manifestVersion}</span> : null}
            </div>
            {item.description ? <div className="mt-1 line-clamp-2 text-sm text-[var(--color-text-secondary)]">{item.description}</div> : null}
            <div className="mt-2 flex flex-wrap gap-x-4 gap-y-1 text-xs text-[var(--color-text-muted)]">
              <span className="break-all font-mono">{item.extensionId}</span>
              <span>{formatExtensionSource(item.sourceUrl)}</span>
              <span>安装：{formatExtensionTime(item.installedAt)}</span>
              {item.updatedAt ? <span>更新：{formatExtensionTime(item.updatedAt)}</span> : null}
            </div>
            {meta.permissions.length > 0 || meta.hostPermissionCount > 0 ? (
              <div className="mt-2 flex flex-wrap gap-1.5">
                {meta.permissions.map((permission) => (
                  <span key={permission} className="rounded-full bg-[var(--color-bg-muted)] px-2 py-0.5 text-xs text-[var(--color-text-muted)]">{permission}</span>
                ))}
                {meta.hostPermissionCount > 0 ? <span className="rounded-full bg-[var(--color-bg-muted)] px-2 py-0.5 text-xs text-[var(--color-text-muted)]">站点权限 {meta.hostPermissionCount}</span> : null}
              </div>
            ) : null}
          </div>
        </div>
        <div className="flex shrink-0 gap-2">
          {storeUrl ? (
            <Button type="button" size="sm" variant="secondary" onClick={() => window.open(storeUrl, '_blank')} className={actionButtonClass}>
              <ExternalLink className="h-4 w-4" />
              商店
            </Button>
          ) : null}
          <Button type="button" size="sm" variant="secondary" onClick={() => onRestrictProfiles(item)} className="min-w-[96px] will-change-transform hover:-translate-y-0.5 active:translate-y-0 active:scale-[0.98]">
            <Users className="h-4 w-4" />
            适用范围
          </Button>
          <Button type="button" size="sm" variant="secondary" onClick={() => onUpdate(item)} disabled={updating} className={actionButtonClass}>
            <RotateCw className={`h-4 w-4 ${updating ? 'animate-spin' : ''}`} />
            更新
          </Button>
          <Button type="button" size="sm" variant="secondary" onClick={() => onToggle(item)} disabled={busy} className={actionButtonClass}>
            <Power className={`h-4 w-4 ${busy && busyAction === 'toggle' ? 'animate-pulse' : ''}`} />
            {item.enabled ? '停用' : '启用'}
          </Button>
          <Button type="button" size="sm" variant="secondary" onClick={() => onDelete(item)} disabled={busy} className={actionButtonClass}>
            <Trash2 className={`h-4 w-4 ${busy && busyAction === 'delete' ? 'animate-pulse' : ''}`} />
            删除
          </Button>
        </div>
      </div>
    </div>
  )
}
