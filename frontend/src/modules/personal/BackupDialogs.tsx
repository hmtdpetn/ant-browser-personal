import { useState } from 'react'
import { Database, Files, FolderOpen, HardDrive } from 'lucide-react'
import { Button, Modal } from '../../shared/components'
import type { BrowserProfile } from '../browser/types'
import { local, problem, type BackupKind, type Plan } from './api'
import { ProfilePicker } from './ProfilePicker'

export const days = ['日', '一', '二', '三', '四', '五', '六']
const modes = [
  {
    kind: 'light',
    name: '轻量备份',
    icon: Database,
    note: '保存数据库和配置，包含实例列表、绑定和设置。运行中也可备份。',
  },
  {
    kind: 'full',
    name: '完整备份',
    icon: HardDrive,
    note: '包含轻量备份和 data 中的实例目录、插件等数据。请先停止所有实例。',
  },
  {
    kind: 'profiles',
    name: '指定实例',
    icon: Files,
    note: '保存所选实例的设置和浏览器目录。只需停止选中的实例。',
  },
] as const

export function CreateDialog({
  profiles,
  initial,
  onClose,
  onCreate,
}: {
  initial: string[]
  profiles: BrowserProfile[]
  onClose: () => void
  onCreate: (k: BackupKind, ids: string[]) => void
}) {
  const [kind, setKind] = useState<BackupKind>(initial.length ? 'profiles' : 'light')
  const [ids, setIds] = useState<string[]>(initial.filter((id) => profiles.some((p) => p.profileId === id)))
  const busy = profiles.filter(
    (p) => p.running && (kind === 'full' || (kind === 'profiles' && ids.includes(p.profileId))),
  ).length
  return (
    <Modal
      open
      onClose={onClose}
      title="新建本地备份"
      width="660px"
      footer={
        <>
          <Button variant="secondary" onClick={onClose}>
            取消
          </Button>
          <Button
            disabled={busy > 0 || (kind === 'profiles' && !ids.length)}
            onClick={() => onCreate(kind, kind === 'profiles' ? ids : [])}
          >
            开始备份
          </Button>
        </>
      }
    >
      <div className="personal-dialog">
        <div className="grid gap-2">
          {modes.map(({ kind: id, name, icon: Icon, note }) => (
            <button key={id} className="ps-tile" aria-pressed={id === kind} onClick={() => setKind(id)}>
              <Icon size={19} />
              <span>
                <span className="ps-strong">{name}</span>
                <span className="ps-sub block">{note}</span>
              </span>
            </button>
          ))}
        </div>
        {kind === 'profiles' && <ProfilePicker profiles={profiles} selected={ids} onChange={setIds} />}
        {busy > 0 && (
          <p className="ps-note ps-warn">有 {busy} 个实例仍在运行。请自行停止后再备份，程序不会自动关窗。</p>
        )}
        <p className="ps-sub">备份为未加密的本地 ZIP，可能包含私人数据。请妥善保管，勿公开分享。</p>
      </div>
    </Modal>
  )
}
export function PlanDialog({
  original,
  profiles,
  onClose,
  onSave,
}: {
  original: Plan
  profiles: BrowserProfile[]
  onClose: () => void
  onSave: (plan: Plan) => Promise<void>
}) {
  const [plan, set] = useState<Plan>(() => ({
    ...original,
    profileIds: original.profileIds.filter((id) => profiles.some((p) => p.profileId === id)),
  }))
  const [custom, setCustom] = useState(!!original.profileIds.length)
  const [saving, setSaving] = useState(false)
  const patch = (change: Partial<Plan>) => set((p) => ({ ...p, ...change }))
  const pick = async () => {
    try {
      const directory = await local().LocalBackupChooseDirectory()
      if (directory) patch({ directory })
    } catch (e) {
      problem(e)
    }
  }
  const save = async () => {
    setSaving(true)
    try {
      await onSave({ ...plan, profileIds: custom ? plan.profileIds : [] })
    } finally {
      setSaving(false)
    }
  }
  const number = (label: string, key: 'everyDays' | 'keepFull' | 'keepLight' | 'maxGB', max: number) => (
    <label className="ps-field">
      {label}
      <input
        className="ps-input"
        type="number"
        min={1}
        max={max}
        value={plan[key] || ''}
        onChange={(e) => patch({ [key]: Number(e.target.value) })}
      />
    </label>
  )
  return (
    <Modal
      open
      onClose={onClose}
      title="备份计划与保存位置"
      width="690px"
      closable={!saving}
      footer={
        <>
          <Button variant="secondary" disabled={saving} onClick={onClose}>
            取消
          </Button>
          <Button
            loading={saving}
            disabled={plan.weekly && custom && !plan.profileIds.length}
            onClick={() => void save()}
          >
            保存计划
          </Button>
        </>
      }
    >
      <div className="personal-dialog">
        <div className="grid gap-2">
          <span className="ps-strong">本地目录</span>
          <div className="ps-actions">
            <input className="ps-input flex-1" aria-label="本地备份目录" readOnly value={plan.directory} />
            <Button variant="secondary" onClick={() => void pick()}>
              <FolderOpen size={16} />
              选择目录
            </Button>
          </div>
          {plan.directory !== original.directory && (
            <p className="ps-sub">新备份将写入所选目录。原有备份保留在旧位置，可从文件恢复。</p>
          )}
        </div>
        <section className="ps-panel">
          <label className="ps-check">
            <input
              type="checkbox"
              checked={plan.daily}
              onChange={(e) => patch({ daily: e.target.checked })}
            />
            <b>定期轻量备份</b>
            <span className="ps-sub">数据库和配置</span>
          </label>
          {plan.daily && (
            <div className="grid grid-cols-2 gap-3">
              {number('间隔天数', 'everyDays', 90)}
              <label className="ps-field">
                执行时间
                <input
                  className="ps-input"
                  type="time"
                  value={plan.dailyTime}
                  onChange={(e) => patch({ dailyTime: e.target.value })}
                />
              </label>
            </div>
          )}
        </section>
        <section className="ps-panel">
          <label className="ps-check">
            <input
              type="checkbox"
              checked={plan.weekly}
              onChange={(e) => patch({ weekly: e.target.checked })}
            />
            <b>每周备份浏览器数据</b>
          </label>
          {plan.weekly && (
            <>
              <div className="grid grid-cols-3 gap-3">
                <label className="ps-field">
                  执行日期
                  <select
                    className="ps-input"
                    value={plan.weekday}
                    onChange={(e) => patch({ weekday: Number(e.target.value) })}
                  >
                    {days.map((d, i) => (
                      <option key={i} value={i}>
                        星期{d}
                      </option>
                    ))}
                  </select>
                </label>
                <label className="ps-field">
                  执行时间
                  <input
                    className="ps-input"
                    type="time"
                    value={plan.weeklyTime}
                    onChange={(e) => patch({ weeklyTime: e.target.value })}
                  />
                </label>
                <label className="ps-field">
                  备份内容
                  <select
                    className="ps-input"
                    value={custom ? 'profiles' : 'full'}
                    onChange={(e) => setCustom(e.target.value === 'profiles')}
                  >
                    <option value="full">完整备份</option>
                    <option value="profiles">指定实例</option>
                  </select>
                </label>
              </div>
              {custom && (
                <ProfilePicker
                  profiles={profiles}
                  selected={plan.profileIds}
                  onChange={(profileIds) => patch({ profileIds })}
                />
              )}
            </>
          )}
        </section>
        <div className="grid gap-2">
          <span className="ps-strong">自动备份保留规则</span>
          <div className="grid grid-cols-3 gap-3">
            {number('轻量保留份数', 'keepLight', 365)}
            {number('每种周备份保留份数', 'keepFull', 100)}
            {number('空间预算 (GiB)', 'maxGB', 10000)}
          </div>
          <p className="ps-sub">只清理本机可校验的旧自动备份。每种类型至少留一份，手动备份始终保留。</p>
        </div>
        <p className="ps-note">
          按电脑本地时间执行。控制器未运行时错过的任务会在下次启动后补做。实例忙时延后，不自动关闭浏览器。
        </p>
      </div>
    </Modal>
  )
}
