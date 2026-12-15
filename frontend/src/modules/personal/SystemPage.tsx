import { useCallback, useEffect, useState } from 'react'
import { Download, ExternalLink, GitBranch, ListOrdered, RefreshCw, SlidersHorizontal, X } from 'lucide-react'
import { BrowserOpenURL } from '../../wailsjs/runtime/runtime'
import { Button, ConfirmModal, Modal, toast } from '../../shared/components'
import { fetchBrowserProfiles } from '../browser/api/profiles'
import { dateTime, listen, local, problem, readableSize, type Limits, type Queue, type Update } from './api'

export function SystemPage() {
  const [update, setUpdate] = useState<Update>()
  const [queue, setQueue] = useState<Queue>()
  const [profiles, setProfiles] = useState<Map<string, string>>(new Map())
  const [limits, setLimits] = useState<Limits>()
  const [port, setPort] = useState<string>()
  const [confirm, setConfirm] = useState(false)
  const [working, setWorking] = useState('')
  const [failure, setFailure] = useState('')
  const [progress, setProgress] = useState<{ done: number; total: number }>()
  const refreshQueue = useCallback(async () => {
    const result = await local().RuntimeQueue()
    setQueue(result)
    if (result.waiting.length) {
      const list = await fetchBrowserProfiles()
      setProfiles(new Map(list.map((p) => [p.profileId, p.profileName])))
    }
  }, [])
  useEffect(() => {
    void local().PersonalUpdateStatus().then(setUpdate).catch(problem)
    void refreshQueue().catch(problem)
    const interval = setInterval(() => {
      void refreshQueue().catch(() => undefined)
    }, 3000)
    const unlisten = listen<{ done: number; total: number }>('personal:update', setProgress)
    return () => {
      clearInterval(interval)
      unlisten?.()
    }
  }, [refreshQueue])
  const act = async (kind: string, task: () => Promise<void>) => {
    setWorking(kind)
    setFailure('')
    try {
      await task()
    } catch (e) {
      setFailure(e instanceof Error ? e.message : String(e))
    } finally {
      setWorking('')
      setProgress(undefined)
    }
  }
  const check = () =>
    act('check', async () => {
      const status = await local().PersonalUpdateCheck()
      setUpdate(status)
      if (!status.available) toast.success('当前已是最新个人版')
    })
  const busy = !!working
  const unavailable = !!(queue?.occupied || queue?.waiting.length)
  return (
    <div className="personal">
      <div>
        <h1>运行与更新</h1>
        <p className="ps-support">管理本机的启动队列和个人版程序</p>
      </div>
      {failure && (
        <div className="ps-note ps-warn ps-bar" role="alert">
          <span>{failure}</span>
          <button aria-label="关闭提示" onClick={() => setFailure('')}>
            <X size={16} />
          </button>
        </div>
      )}
      <section className="ps-card">
        <header className="ps-bar">
          <h2 className="ps-actions">
            <GitBranch size={17} />
            个人版更新
          </h2>
          <Button
            size="sm"
            variant="ghost"
            onClick={() =>
              BrowserOpenURL(update?.page || 'https://github.com/hmtdpetn/ant-browser-personal/releases')
            }
          >
            发布记录 <ExternalLink size={14} />
          </Button>
        </header>
        <div className="ps-row">
          <div className="min-w-0">
            <div className="ps-actions">
              <span className="text-xl font-semibold">v{update?.current || '…'}</span>
              {update?.available ? (
                <span className="ps-badge ps-good">可更新至 v{update.latest}</span>
              ) : update?.checked ? (
                <span className="ps-badge">已是最新</span>
              ) : null}
            </div>
            <p className="ps-sub mt-1">
              hmtdpetn / ant-browser-personal ·{' '}
              {update?.checked ? '上次检查 ' + dateTime(update.checked) : '尚未检查更新'}
            </p>
          </div>
          <div className="ps-actions">
            <Button
              variant={update?.available ? 'secondary' : 'primary'}
              disabled={busy}
              loading={working === 'check'}
              onClick={() => void check()}
            >
              {working !== 'check' && <RefreshCw size={15} />}检查更新
            </Button>
            {update?.available && update.supported && (
              <Button
                disabled={busy || unavailable}
                loading={working === 'install'}
                onClick={() => setConfirm(true)}
              >
                {working !== 'install' && <Download size={15} />}下载并更新 · {readableSize(update.size)}
              </Button>
            )}
          </div>
        </div>
        {working === 'install' && (
          <div className="ps-row">
            <div className="flex-1">
              <div className="ps-bar">
                <span>
                  {progress && progress.done >= progress.total
                    ? '校验、备份和预检通过后将自动重启'
                    : '正在下载个人版更新，请保持控制器运行'}
                </span>
                {progress && (
                  <span className="ps-sub">
                    {readableSize(progress.done)} / {readableSize(progress.total)}
                  </span>
                )}
              </div>
              {(!progress || progress.done < progress.total) && (
                <Button
                  size="sm"
                  variant="secondary"
                  className="mt-2"
                  onClick={() => void local().PersonalUpdateCancel().catch(problem)}
                >
                  取消下载
                </Button>
              )}
              {progress && (
                <div className="ps-progress">
                  <span style={{ width: `${(100 * progress.done) / progress.total}%` }} />
                </div>
              )}
            </div>
          </div>
        )}
        {update?.available && (!update.supported || unavailable) && (
          <div className="ps-row">
            <p className="ps-note">
              {!update.supported
                ? '当前安装方式或发布包不支持自动替换。请从发布记录获取对应平台安装包。'
                : '请先停止正在运行的实例，并清空启动队列。更新不会强制关闭实例。'}
            </p>
          </div>
        )}
        <div className="ps-row">
          <div>
            <label className="ps-check">
              <input
                type="checkbox"
                disabled={busy || !update}
                checked={!!update?.checkOnStart}
                onChange={(e) => {
                  const enabled = e.target.checked
                  void act('toggle', async () => {
                    await local().PersonalUpdateOnStart(enabled)
                    setUpdate(await local().PersonalUpdateStatus())
                  })
                }}
              />
              启动时检查稳定版
            </label>
            <p className="ps-sub mt-1">只提醒，不自动安装。不会向 GitHub 上传实例、代理或配置。</p>
          </div>
          <Button
            variant="secondary"
            size="sm"
            disabled={busy}
            onClick={() => setPort(update?.port ? String(update.port) : '')}
          >
            下载网络 · {update?.port ? '本机 ' + update.port : '默认'}
          </Button>
        </div>
      </section>
      <section className="ps-card">
        <header className="ps-bar">
          <h2 className="ps-actions">
            <ListOrdered size={18} />
            实例启动队列
          </h2>
          <Button
            variant="secondary"
            size="sm"
            disabled={!queue || busy}
            onClick={() => setLimits(queue?.limits)}
          >
            <SlidersHorizontal size={14} />
            调整限制
          </Button>
        </header>
        <div className="ps-row">
          <div className="ps-columns w-full">
            <div>
              <span className="ps-sub">运行或启动中</span>
              <div className="ps-strong">{queue?.occupied ?? '—'} 个</div>
            </div>
            <div>
              <span className="ps-sub">同时运行上限</span>
              <div className="ps-strong">
                {queue?.limits.maxRunning ? queue.limits.maxRunning + ' 个' : '不限'}
              </div>
            </div>
            <div>
              <span className="ps-sub">启动间隔</span>
              <div className="ps-strong">
                {queue?.limits.intervalMs ? queue.limits.intervalMs + ' 毫秒' : '无额外等待'}
              </div>
            </div>
          </div>
        </div>
        {!queue?.waiting.length && (
          <div className="ps-row">
            <span className="ps-sub">当前没有等待启动的实例</span>
          </div>
        )}
        {queue?.waiting.map((id, i) => (
          <div key={id} className="ps-row">
            <div className="ps-actions">
              <span className="ps-badge">排队 {i + 1}</span>
              {profiles.get(id) || id}
            </div>
            <Button
              size="sm"
              variant="secondary"
              disabled={busy}
              onClick={() =>
                void act('cancel', async () => {
                  if (!(await local().RuntimeCancelLaunch(id))) toast.warning('实例已离开队列')
                  await refreshQueue()
                })
              }
            >
              取消排队
            </Button>
          </div>
        ))}
      </section>
      {limits && (
        <Modal
          open
          title="调整启动限制"
          onClose={() => setLimits(undefined)}
          footer={
            <>
              <Button variant="secondary" onClick={() => setLimits(undefined)}>
                取消
              </Button>
              <Button
                disabled={busy}
                onClick={() =>
                  void act('limits', async () => {
                    await local().RuntimeSaveLimits(limits)
                    setLimits(undefined)
                    await refreshQueue()
                    toast.success('启动限制已保存')
                  })
                }
              >
                保存
              </Button>
            </>
          }
        >
          <div className="personal-dialog">
            <label className="ps-field">
              最多同时运行的实例数
              <input
                type="number"
                min="0"
                max="9999"
                className="ps-input"
                value={limits.maxRunning}
                onChange={(e) => setLimits({ ...limits, maxRunning: Number(e.target.value) })}
              />
            </label>
            <label className="ps-field">
              相邻启动间隔（毫秒）
              <input
                type="number"
                min="0"
                max="60000"
                step="100"
                className="ps-input"
                value={limits.intervalMs}
                onChange={(e) => setLimits({ ...limits, intervalMs: Number(e.target.value) })}
              />
            </label>
            <p className="ps-note">
              0 代表不限。达到上限后按顺序等待，不影响已打开的实例。下调上限不会关窗。
            </p>
            {failure && <p className="ps-error">{failure}</p>}
          </div>
        </Modal>
      )}
      {port !== undefined && (
        <Modal
          open
          title="更新下载网络"
          onClose={() => setPort(undefined)}
          footer={
            <>
              <Button variant="secondary" onClick={() => setPort(undefined)}>
                取消
              </Button>
              <Button
                disabled={busy}
                onClick={() =>
                  void act('port', async () => {
                    await local().PersonalUpdatePort(Number(port))
                    setPort(undefined)
                    setUpdate(await local().PersonalUpdateStatus())
                  })
                }
              >
                保存
              </Button>
            </>
          }
        >
          <div className="personal-dialog">
            <label className="ps-field">
              本机 HTTP 代理端口
              <input
                type="number"
                min="1"
                max="65535"
                placeholder="留空使用默认网络"
                value={port}
                className="ps-input"
                onChange={(e) => setPort(e.target.value)}
              />
            </label>
            <p className="ps-sub">
              如已有本机代理，可填写 127.0.0.1 的 HTTP 或混合端口。只用于个人版检查和下载，不影响实例出口。
            </p>
            {failure && <p className="ps-error">{failure}</p>}
          </div>
        </Modal>
      )}
      <ConfirmModal
        open={confirm}
        onClose={() => setConfirm(false)}
        title={`更新至 v${update?.latest}`}
        content="将从个人版 GitHub 下载并校验安装包，备份旧程序、数据库和配置。通过预检后控制器会自动退出并重启，实例目录和连接器保持不变。"
        confirmText="下载并更新"
        cancelText="取消"
        onConfirm={() =>
          void act('install', async () => {
            if (update) await local().PersonalUpdateInstall(update.latest)
          })
        }
      />
    </div>
  )
}
