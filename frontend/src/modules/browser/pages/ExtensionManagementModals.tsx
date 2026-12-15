import { useEffect, useState } from 'react'
import { ExternalLink, Search } from 'lucide-react'
import { Button, Input, Modal, toast } from '../../../shared/components'
import type { BrowserExtension, BrowserProfile } from '../types'
import type { BrowserExtensionManualDownloadFile, BrowserExtensionManualInstallGuide } from '../api/extensions'
import { fetchBrowserProfiles } from '../api/profiles'
import { extensionHistoryActionLabel, formatExtensionTime, type ExtensionHistoryRecord } from './extensionManagementUtils'
import { ProfilePicker } from '../../personal/ProfilePicker'
import { local, problem, type Scope } from '../../personal/api'

export interface ExtensionProfileLimitModalProps {
  open: boolean
  extension: BrowserExtension | null
  onClose: () => void
  onSaved: () => void
}
type Mode = Exclude<Scope['mode'],'legacy'>
export function ExtensionProfileLimitModal({ open, extension, onClose, onSaved }: ExtensionProfileLimitModalProps) {
  const [profiles, setProfiles] = useState<BrowserProfile[]>([])
  const [scope, setScope] = useState<Scope>()
  const [mode, setMode] = useState<Mode>('only')
  const [ids, setIds] = useState<string[]>([])
  const [saving, setSaving] = useState(false)
  const [error, setError] = useState('')
  useEffect(() => {
    if (!open || !extension) return
    let current = true
    setScope(undefined)
    setError('')
    Promise.all([fetchBrowserProfiles(), local().PersonalExtensionScopes()]).then(([list, items]) => {
      if (!current) return
      const s = items.find(v => v.extensionId === extension.extensionId)
      if (!s) throw new Error('插件已变化，请刷新')
      setProfiles(list)
      setScope(s)
      const initial = s.mode === 'legacy' ? (s.assigned.length === list.length && list.length ? 'all' : 'only') : s.mode
      setMode(initial)
      setIds(initial === 'only' ? s.assigned : initial === 'except' ? list.filter(p => !s.assigned.includes(p.profileId)).map(p => p.profileId) : [])
    }).catch(e => {if (current) setError(String(e))})
    return () => {current = false}
  }, [open, extension])

  const save = async () => {
    if (!extension || !scope) return
    setSaving(true)
    try {
      await local().PersonalExtensionAssign(extension.extensionId,mode,ids)
      toast.success('已保存此插件的适用范围，下次启动实例时生效')
      onSaved()
      onClose()
    } catch (e) { problem(e) } finally { setSaving(false) }
  }
  const next = mode==='all' ? profiles.length : mode==='only' ? ids.length : profiles.length-ids.length
  return <Modal open={open} title="插件适用范围" onClose={onClose} width="700px" closable={!saving} footer={<>
    <Button variant="secondary" onClick={onClose} disabled={saving}>取消</Button>
    <Button loading={saving} disabled={!scope} onClick={() => void save()}>保存范围</Button>
  </>}>
    <div className="personal-dialog">
      {!scope ? <div className="ps-empty">{error || '正在读取实例…'}</div> : <>
        <div className="ps-bar"><span className="ps-strong break-all">{extension?.name || extension?.extensionId}</span><span className="ps-badge">当前已分配 {scope.assigned.length} 个</span></div>
        <div className="ps-tabs justify-self-start">
          {([['all','全部实例'],['only','仅选中实例'],['except','排除选中实例']] as const).map(([id,label]) =>
            <button key={id} className="ps-tab" aria-pressed={mode===id} onClick={() => {
              if (mode === id) return
              setMode(id)
              setIds(id==='only' ? scope.assigned : id==='except' ? profiles.filter(p=>!scope.assigned.includes(p.profileId)).map(p=>p.profileId) : [])
            }}>{label}</button>)}
        </div>
        {mode!=='all' && <ProfilePicker profiles={profiles} selected={ids} onChange={setIds} assigned={scope.assigned}/>}
        <div className="ps-note">
          保存后适用于 {next} / {profiles.length} 个实例。{mode==='only'?'新实例默认不加载。':'新实例默认加载。'}
          只修改当前插件，不清除插件数据。{extension?.enabled?'重启实例后生效。':'此插件已全局停用，重新启用后生效。'}
        </div>
      </>}
    </div>
  </Modal>
}

export interface ExtensionHistoryModalProps {
  open: boolean
  records: ExtensionHistoryRecord[]
  onClose: () => void
  onPick: (record: ExtensionHistoryRecord) => void
  onClear: () => void
}

export function ExtensionHistoryModal({ open, records, onClose, onPick, onClear }: ExtensionHistoryModalProps) {
  return (
    <Modal
      open={open}
      onClose={onClose}
      title="插件历史"
      width="760px"
      footer={(
        <>
          <Button variant="secondary" onClick={onClear} disabled={records.length === 0}>清空历史</Button>
          <Button onClick={onClose}>关闭</Button>
        </>
      )}
    >
      <div className="max-h-[520px] overflow-y-auto">
        {records.length === 0 ? (
          <div className="rounded-xl border border-dashed border-[var(--color-border-default)] bg-[var(--color-bg-muted)] px-4 py-8 text-center text-sm text-[var(--color-text-muted)]">
            暂无历史记录
          </div>
        ) : (
          <div className="space-y-2">
            {records.map((record) => (
              <div key={record.id} className="rounded-xl border border-[var(--color-border-default)] bg-[var(--color-bg-surface)] p-3">
                <div className="flex flex-col gap-3 md:flex-row md:items-start md:justify-between">
                  <div className="min-w-0">
                    <div className="flex flex-wrap items-center gap-2">
                      <span className="rounded-full bg-[var(--color-bg-muted)] px-2 py-0.5 text-xs text-[var(--color-text-muted)]">{extensionHistoryActionLabel(record.action)}</span>
                      <span className={record.ok ? 'text-xs text-green-600' : 'text-xs text-red-500'}>{record.ok ? '成功' : '失败'}</span>
                      <span className="text-xs text-[var(--color-text-muted)]">{formatExtensionTime(record.createdAt)}</span>
                    </div>
                    <div className="mt-1 truncate text-sm font-medium text-[var(--color-text-primary)]">{record.name || record.extensionId || record.query}</div>
                    {record.extensionId ? <div className="mt-1 break-all font-mono text-xs text-[var(--color-text-muted)]">{record.extensionId}</div> : null}
                    {record.proxyLabel ? <div className="mt-1 text-xs text-[var(--color-text-muted)]">{record.proxyLabel}</div> : null}
                    {record.message ? <div className="mt-1 line-clamp-2 text-xs text-[var(--color-text-muted)]">{record.message}</div> : null}
                  </div>
                  <div className="flex shrink-0 gap-2">
                    <Button type="button" size="sm" variant="secondary" onClick={() => onPick(record)}>
                      <Search className="h-4 w-4" />
                      使用
                    </Button>
                    {record.storeUrl ? (
                      <Button type="button" size="sm" variant="secondary" onClick={() => window.open(record.storeUrl, '_blank', 'noopener,noreferrer')}>
                        <ExternalLink className="h-4 w-4" />
                        商店页
                      </Button>
                    ) : null}
                  </div>
                </div>
              </div>
            ))}
          </div>
        )}
      </div>
    </Modal>
  )
}

export interface ManualInstallModalProps {
  open: boolean
  guide: BrowserExtensionManualInstallGuide | null
  files: BrowserExtensionManualDownloadFile[]
  loading: boolean
  fileLoading: boolean
  importingFileName: string
  onClose: () => void
  onOpenDownloadDir: () => void
  onRefreshFiles: () => void
  onImportFile: (fileName: string) => void
  onImportDirectory: () => void
}

function formatFileSize(sizeBytes: number): string {
  if (!Number.isFinite(sizeBytes) || sizeBytes <= 0) return '0 B'
  if (sizeBytes < 1024) return `${sizeBytes} B`
  if (sizeBytes < 1024 * 1024) return `${(sizeBytes / 1024).toFixed(1)} KB`
  return `${(sizeBytes / 1024 / 1024).toFixed(1)} MB`
}

export function ManualInstallModal({ open, guide, files, loading, fileLoading, importingFileName, onClose, onOpenDownloadDir, onRefreshFiles, onImportFile, onImportDirectory }: ManualInstallModalProps) {
  const copyText = async (value: string, label: string) => {
    if (!value) return
    await navigator.clipboard?.writeText(value)
    toast.success(`${label}已复制`)
  }

  return (
    <Modal open={open} onClose={onClose} title="手动安装插件" width="720px">
      {loading ? (
        <div className="py-8 text-center text-sm text-[var(--color-text-muted)]">正在生成安装信息...</div>
      ) : guide ? (
        <div className="space-y-4">
          <div className="rounded-xl border border-[var(--color-border-default)] bg-[var(--color-bg-muted)] p-3">
            <div className="text-xs text-[var(--color-text-muted)]">插件 ID</div>
            <div className="mt-1 break-all font-mono text-sm text-[var(--color-text-primary)]">{guide.extensionId}</div>
          </div>

          <div className="space-y-2">
            <div className="text-sm font-medium text-[var(--color-text-primary)]">1. 复制下载地址，用浏览器或下载器下载 CRX</div>
            <div className="flex items-center gap-2">
              <Input value={guide.downloadUrl} readOnly className="min-w-0 flex-1 font-mono text-xs" />
              <Button type="button" variant="secondary" className="shrink-0 whitespace-nowrap px-3" onClick={() => copyText(guide.downloadUrl, '下载地址')}>复制</Button>
            </div>
          </div>

          <div className="space-y-2">
            <div className="text-sm font-medium text-[var(--color-text-primary)]">2. 推荐保存到这个文件夹</div>
            <div className="flex items-center gap-2">
              <Input value={`${guide.downloadDir}\${guide.fileName}`} readOnly className="min-w-0 flex-1 font-mono text-xs" />
              <Button type="button" variant="secondary" className="shrink-0 whitespace-nowrap px-3" onClick={() => copyText(guide.downloadDir, '文件夹路径')}>复制</Button>
              <Button type="button" variant="secondary" className="shrink-0 whitespace-nowrap px-3" onClick={onOpenDownloadDir}>打开</Button>
            </div>
          </div>

          <div className="space-y-2 rounded-xl border border-[var(--color-border-default)] bg-[var(--color-bg-surface)] p-3">
            <div className="flex items-center justify-between gap-2">
              <div className="text-sm font-medium text-[var(--color-text-primary)]">3. 选择下载目录里的插件包导入</div>
              <Button type="button" size="sm" variant="secondary" onClick={onRefreshFiles} loading={fileLoading}>扫描目录</Button>
            </div>
            <div className="text-xs text-[var(--color-text-muted)]">只扫描上面文件夹里的 `.crx` / `.zip` 文件；如果你已经解压成插件目录，点“导入目录”。</div>
            <div className="max-h-52 overflow-y-auto rounded-lg border border-[var(--color-border-default)] bg-[var(--color-bg-muted)]">
              {files.length === 0 ? (
                <div className="px-3 py-5 text-center text-xs text-[var(--color-text-muted)]">目录里还没有可导入的 `.crx` / `.zip` 文件</div>
              ) : files.map((file) => (
                <div key={file.fileName} className="flex items-center justify-between gap-3 border-b border-[var(--color-border-default)] px-3 py-2 last:border-b-0">
                  <div className="min-w-0">
                    <div className="truncate text-sm font-medium text-[var(--color-text-primary)]">{file.fileName}</div>
                    <div className="mt-0.5 text-xs text-[var(--color-text-muted)]">{formatFileSize(file.sizeBytes)} · {file.updatedAt}</div>
                  </div>
                  <Button type="button" size="sm" onClick={() => onImportFile(file.fileName)} loading={importingFileName === file.fileName}>导入</Button>
                </div>
              ))}
            </div>
            <div className="flex flex-wrap gap-2">
              <Button type="button" size="sm" variant="secondary" onClick={onImportDirectory}>导入目录</Button>
              {guide.storeUrl ? (
                <Button type="button" size="sm" variant="secondary" onClick={() => window.open(guide.storeUrl, '_blank', 'noopener,noreferrer')}>商店页</Button>
              ) : null}
            </div>
          </div>
        </div>
      ) : (
        <div className="py-8 text-center text-sm text-[var(--color-text-muted)]">请输入插件 ID 或 Chrome Web Store 链接</div>
      )}
    </Modal>
  )
}

export interface DownloadDirectoryInstallModalProps {
  open: boolean
  files: BrowserExtensionManualDownloadFile[]
  fileLoading: boolean
  importingFileName: string
  onClose: () => void
  onOpenDownloadDir: () => void
  onRefreshFiles: () => void
  onImportFile: (fileName: string) => void
}

export function DownloadDirectoryInstallModal({ open, files, fileLoading, importingFileName, onClose, onOpenDownloadDir, onRefreshFiles, onImportFile }: DownloadDirectoryInstallModalProps) {
  return (
    <Modal
      open={open}
      onClose={onClose}
      title="从下载目录安装"
      width="680px"
      footer={(
        <>
          <Button variant="secondary" onClick={onOpenDownloadDir}>打开目录</Button>
          <Button variant="secondary" onClick={onRefreshFiles} loading={fileLoading}>重新扫描</Button>
          <Button onClick={onClose}>关闭</Button>
        </>
      )}
    >
      <div className="max-h-[420px] overflow-y-auto rounded-lg border border-[var(--color-border-default)] bg-[var(--color-bg-muted)]">
        {fileLoading ? (
          <div className="px-3 py-8 text-center text-sm text-[var(--color-text-muted)]">正在扫描下载目录...</div>
        ) : files.length === 0 ? (
          <div className="px-3 py-8 text-center text-sm text-[var(--color-text-muted)]">没有找到可导入的 `.crx` / `.zip` 文件</div>
        ) : files.map((file) => (
          <div key={file.fileName} className="flex items-center justify-between gap-3 border-b border-[var(--color-border-default)] px-3 py-2 last:border-b-0">
            <div className="min-w-0">
              <div className="truncate text-sm font-medium text-[var(--color-text-primary)]">{file.fileName}</div>
              <div className="mt-0.5 text-xs text-[var(--color-text-muted)]">{formatFileSize(file.sizeBytes)} · {file.updatedAt}</div>
            </div>
            <Button type="button" size="sm" onClick={() => onImportFile(file.fileName)} loading={importingFileName === file.fileName}>导入</Button>
          </div>
        ))}
      </div>
    </Modal>
  )
}
