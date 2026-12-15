import { useCallback, useEffect, useState } from 'react'
import { useLocation, useNavigate } from 'react-router-dom'
import {
  Archive as ArchiveIcon,
  CalendarClock,
  CheckCircle2,
  FileArchive,
  FolderOpen,
  HardDrive,
  Plus,
  RefreshCw,
  ShieldCheck,
} from 'lucide-react'
import { Button, toast } from '../../shared/components'
import { fetchBrowserProfiles } from '../browser/api/profiles'
import type { BrowserProfile } from '../browser/types'
import {
  local,
  listen,
  dateTime,
  readableSize,
  problem,
  type Choice,
  type History,
  type Preview,
  type Plan,
} from './api'
import { CreateDialog, days, PlanDialog } from './BackupDialogs'
import { RestoreDialog } from './RestoreDialog'

type Progress = { phase: string; done: number; total: number }
const phases: Record<string, string> = {
  collecting: '准备快照',
  writing: '正在压缩',
  checking: '校验文件',
  packing: '正在压缩',
}
export function BackupsPage() {
  const navigate = useNavigate()
  const location = useLocation()
  const [initial, setInitial] = useState<string[]>([])
  const [data, setData] = useState<History>()
  const [profiles, setProfiles] = useState<BrowserProfile[]>([])
  const [dialog, setDialog] = useState<'create' | 'plan' | ''>('')
  const [preview, setPreview] = useState<{ id: string; data: Preview }>()
  const [task, setTask] = useState('')
  const [progress, setProgress] = useState<Progress>()
  const [filter, setFilter] = useState('all')
  const [error, setError] = useState('')
  const [verified, setVerified] = useState('')
  const reload = useCallback(async () => {
    try {
      const h = await local().LocalBackupHistory()
      setData({ ...h, plan: { ...h.plan, profileIds: h.plan.profileIds || [] }, records: h.records || [] })
      setError(h.problem || '')
    } catch (e) {
      setError(String(e))
    }
  }, [])
  useEffect(() => {
    void reload()
    return listen<Progress>('personal:backup', (value) => {
      if (value.phase === 'idle') {
        setProgress(undefined)
        void reload()
      } else setProgress(value)
    })
  }, [reload])
  const run = async (name: string, action: () => Promise<void>) => {
    setTask(name)
    try {
      await action()
    } catch (e) {
      problem(e)
    } finally {
      setTask('')
      setProgress(undefined)
      await reload()
    }
  }
  const open = async (which: 'create' | 'plan') => {
    try {
      setProfiles(await fetchBrowserProfiles())
      setDialog(which)
    } catch (e) {
      problem(e)
    }
  }
  useEffect(() => {
    const ids = location.state?.selectedIds
    if (!data || !Array.isArray(ids) || !ids.length) return
    navigate(location.pathname, { replace: true, state: null })
    if (data.pending || data.active) return
    setInitial(ids)
    void open('create')
  }, [data, location, navigate])
  const inspect = (key?: string) =>
    run('正在读取备份', async () => {
      const id = key || (await local().LocalBackupPickArchive())
      if (id) setPreview({ id, data: await local().LocalBackupPreview(id) })
    })
  const savePlan = async (plan: Plan) =>
    run('保存计划', async () => {
      await local().LocalBackupSavePlan(plan)
      setDialog('')
      toast.success('备份计划已保存')
    })
  const restore = async (all: boolean, choices: Choice[]) => {
    if (!preview) return
    const current = preview
    setPreview(undefined)
    await run('校验并恢复', async () => {
      const result = await local().LocalBackupRestore(current.id, current.data.token, all, choices)
      toast.success(result, 6500)
    })
  }
  const busy = !!(task || data?.active || progress)
  const plan = data?.plan
  const records = data?.records || []
  const visible = records.filter((r) => filter === 'all' || (filter === 'auto' ? r.automatic : !r.automatic))
  const total = records.reduce((sum, item) => sum + item.size, 0)
  return (
    <div className="personal">
      <div className="ps-bar">
        <div>
          <h1>本地备份</h1>
          <p className="ps-support">备份、校验与恢复浏览器数据</p>
        </div>
        <div className="ps-actions">
          <Button variant="secondary" disabled={busy || !!data?.pending} onClick={() => void inspect()}>
            <FolderOpen size={16} />
            从文件恢复
          </Button>
          <Button
            disabled={busy || !plan || !!data?.pending}
            onClick={() => {
              setInitial([])
              void open('create')
            }}
          >
            <Plus size={16} /> 新建备份
          </Button>
        </div>
      </div>
      {error && (
        <div className="ps-note ps-warn ps-bar">
          {error}
          <Button size="sm" variant="secondary" onClick={() => void reload()}>
            重试
          </Button>
        </div>
      )}
      {data?.pending && (
        <div className="ps-note ps-warn ps-bar">
          {data.pending}
          <Button
            variant="secondary"
            size="sm"
            disabled={busy}
            onClick={() =>
              void run('正在取消', async () => {
                await local().LocalBackupCancelRestore()
                toast.success('待恢复任务已取消')
              })
            }
          >
            取消恢复
          </Button>
        </div>
      )}
      {busy && (
        <div className="ps-note" role="status">
          <div className="ps-bar">
            <b>{progress ? phases[progress.phase] || task || '正在备份' : task || data?.active}</b>
            <span>
              {progress?.total
                ? `${progress.done.toLocaleString()} / ${progress.total.toLocaleString()} 个文件`
                : '请保持控制器运行'}
            </span>
          </div>
          {progress && progress.total > 0 && (
            <div className="ps-progress">
              <span style={{ width: `${(progress.done * 100) / progress.total}%` }} />
            </div>
          )}
        </div>
      )}
      {plan && (
        <section className="ps-card">
          <div className="ps-row">
            <div className="ps-actions min-w-0 flex-1">
              <HardDrive size={20} className="shrink-0 text-[var(--color-accent)]" />
              <div className="min-w-0">
                <div className="ps-strong break-all" title={plan.directory}>
                  {plan.directory}
                </div>
                <p className="ps-sub">
                  {records.length} 份本地备份 · 已用 {readableSize(total)} · 自动备份预算 {plan.maxGB} GiB
                </p>
              </div>
            </div>
            <Button variant="secondary" disabled={busy || !!data?.pending} onClick={() => void open('plan')}>
              <CalendarClock size={15} />
              备份计划
            </Button>
          </div>
          <div className="ps-row bg-[var(--color-bg-muted)]/40">
            <div className="ps-columns flex-1">
              <div>
                <div className="ps-actions">
                  <span className="ps-strong">轻量备份</span>
                  <span className="ps-badge">
                    {plan.daily
                      ? `每${plan.everyDays === 1 ? '天' : plan.everyDays + ' 天'} ${plan.dailyTime}`
                      : '未启用'}
                  </span>
                </div>
                <p className="ps-sub mt-1">
                  {data?.lastLight ? '上次执行 ' + dateTime(data.lastLight) : '保存数据库和配置'} · 保留{' '}
                  {plan.keepLight} 份
                </p>
              </div>
              <div>
                <div className="ps-actions">
                  <span className="ps-strong">
                    {plan.profileIds.length ? `指定 ${plan.profileIds.length} 个实例` : '完整备份'}
                  </span>
                  <span className="ps-badge">
                    {plan.weekly ? `每周${days[plan.weekday]} ${plan.weeklyTime}` : '未启用'}
                  </span>
                </div>
                <p className="ps-sub mt-1">
                  {data?.lastFull ? '上次执行 ' + dateTime(data.lastFull) : '实例忙时自动延后'} · 保留{' '}
                  {plan.keepFull} 份
                </p>
              </div>
            </div>
          </div>
        </section>
      )}
      <section className="ps-card">
        <header className="ps-bar">
          <h2>备份历史</h2>
          <div className="ps-actions">
            <div className="ps-tabs">
              {[
                ['all', '全部'],
                ['manual', '手动'],
                ['auto', '自动'],
              ].map(([id, name]) => (
                <button
                  key={id}
                  className="ps-tab"
                  aria-pressed={filter === id}
                  onClick={() => setFilter(id)}
                >
                  {name}
                </button>
              ))}
            </div>
            <Button
              variant="ghost"
              size="sm"
              aria-label="刷新备份历史"
              title="刷新"
              disabled={busy}
              onClick={() => void reload()}
            >
              <RefreshCw size={15} />
            </Button>
          </div>
        </header>
        {visible.length === 0 ? (
          <div className="ps-empty">
            <ArchiveIcon size={30} strokeWidth={1.5} />
            <div className="ps-strong">
              {!data
                ? error
                  ? '无法读取备份目录'
                  : '正在读取备份目录'
                : records.length
                  ? '没有符合条件的备份'
                  : '当前目录暂无个人版备份'}
            </div>
            {!records.length && data && <p>首次使用可先建一份轻量备份，无需停止浏览器。</p>}
          </div>
        ) : (
          <div className="overflow-x-auto">
            <table className="ps-table">
              <thead>
                <tr>
                  <th>备份内容</th>
                  <th>创建时间</th>
                  <th>实例</th>
                  <th>大小</th>
                  <th>操作</th>
                </tr>
              </thead>
              <tbody>
                {visible.map((r) => (
                  <tr key={r.id}>
                    <td>
                      <div className="ps-actions">
                        <FileArchive size={17} />
                        <div>
                          <div className="ps-strong" title={`ant-${r.id}.zip`}>
                            {r.name}
                          </div>
                          <p className="ps-sub">
                            {r.kind === 'invalid'
                              ? '清单异常'
                              : `${r.automatic ? '自动' : '手动'} · v${r.appVersion}`}
                          </p>
                        </div>
                      </div>
                    </td>
                    <td className="whitespace-nowrap">{dateTime(r.createdAt)}</td>
                    <td>{r.count}</td>
                    <td className="whitespace-nowrap">{readableSize(r.size)}</td>
                    <td>
                      <div className="ps-actions justify-end flex-nowrap">
                        <Button
                          size="sm"
                          variant="ghost"
                          disabled={busy}
                          onClick={() =>
                            void run('校验备份', async () => {
                              const checked = await local().LocalBackupVerify(r.id)
                              setVerified(r.id)
                              toast.success(`已核对 ${checked.files.toLocaleString()} 个文件，校验通过`)
                            })
                          }
                        >
                          {verified === r.id ? (
                            <CheckCircle2 size={14} className="ps-good" />
                          ) : (
                            <ShieldCheck size={14} />
                          )}
                          校验
                        </Button>
                        <Button
                          size="sm"
                          variant="secondary"
                          disabled={busy || !!data?.pending || r.kind === 'invalid'}
                          onClick={() => void inspect(r.id)}
                        >
                          恢复
                        </Button>
                      </div>
                    </td>
                  </tr>
                ))}
              </tbody>
            </table>
          </div>
        )}
      </section>
      <p className="ps-sub">
        这里列出个人版 2.4 起生成的本地
        ZIP。旧格式请从系统设置中的旧版备份工具导入。升级前快照单独保存，不参与定时清理。
      </p>
      {dialog === 'create' && (
        <CreateDialog
          initial={initial}
          profiles={profiles}
          onClose={() => setDialog('')}
          onCreate={(kind, ids) => {
            setDialog('')
            void run('创建本地备份', async () => {
              const item = await local().LocalBackupCreate(kind, ids)
              setFilter('all')
              setVerified(item.id)
              toast.success(`${item.name}已完成，校验通过`)
            })
          }}
        />
      )}
      {dialog === 'plan' && plan && (
        <PlanDialog original={plan} profiles={profiles} onClose={() => setDialog('')} onSave={savePlan} />
      )}
      {preview && (
        <RestoreDialog
          preview={preview.data}
          onClose={() => setPreview(undefined)}
          onRestore={(all, items) => void restore(all, items)}
        />
      )}
    </div>
  )
}
