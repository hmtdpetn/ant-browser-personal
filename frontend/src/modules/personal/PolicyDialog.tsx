import { useState } from 'react'
import { Button, Modal, toast } from '../../shared/components'
import type { BrowserProxy } from '../browser/types'
import { local, problem, type Policy, type ProxyChoices } from './api'

export const policyNames = {
  fixed: '固定节点',
  preferred: '首选节点',
  latency: '最低延迟',
  roundRobin: '按顺序轮换',
}
interface Props {
  profileId: string
  running: boolean
  fixedId: string
  nodes: BrowserProxy[]
  data: ProxyChoices
  onClose: () => void
  onSaved: () => void
}
export function PolicyDialog({ profileId, running, fixedId, nodes, data, onClose, onSaved }: Props) {
  const existing = data.policies.find((p) => p.profileId === profileId)
  const [p, setP] = useState<Policy>(
    existing || { profileId, mode: 'fixed', preferredId: '', setId: '', failover: false },
  )
  const [saving, setSaving] = useState(false)
  const group = data.sets.find((s) => s.id === p.setId)
  const selectable = nodes.filter(
    (n) => group?.members.includes(n.proxyId) && !data.missing.includes(n.proxyId),
  )
  const fixed = nodes.find((n) => n.proxyId === fixedId)
  const disabled =
    p.mode !== 'fixed' &&
    (running ||
      !group ||
      (p.mode === 'preferred' && !selectable.some((n) => n.proxyId === p.preferredId)) ||
      (p.failover && selectable.length < 2))
  const save = async () => {
    setSaving(true)
    try {
      await local().PersonalSaveProxyPolicy(p)
      toast.success(p.mode === 'fixed' ? '已恢复固定节点' : '仅此实例将在下次启动时使用所选策略')
      onSaved()
    } catch (e) {
      problem(e)
    } finally {
      setSaving(false)
    }
  }
  return (
    <Modal
      open
      onClose={onClose}
      title="此实例的代理策略"
      width="570px"
      closable={!saving}
      footer={
        <>
          <Button variant="secondary" disabled={saving} onClick={onClose}>
            取消
          </Button>
          <Button
            disabled={disabled || (!existing && p.mode === 'fixed')}
            loading={saving}
            onClick={() => void save()}
          >
            保存策略
          </Button>
        </>
      }
    >
      <div className="personal-dialog">
        <p className="ps-support">固定绑定 · {fixed?.proxyName || '当前自定义配置'}</p>
        <label className="ps-field">
          启动时如何选择代理
          <select
            className="ps-input"
            value={p.mode}
            onChange={(e) => setP({ ...p, mode: e.target.value as Policy['mode'] })}
          >
            {Object.entries(policyNames).map(([mode, label]) => (
              <option key={mode} value={mode} disabled={mode !== 'fixed' && (!data.sets.length || running)}>
                {label}
              </option>
            ))}
          </select>
        </label>
        {p.mode === 'fixed' ? (
          <p className="ps-note">
            {existing
              ? '保存后将取消自动选择和故障切换，恢复上方固定绑定。'
              : '默认只使用你手选的固定节点。仅想方便选择时，直接在代理选择器中点虚拟组即可。'}
            {!data.sets.length && ' 请先到代理池新建虚拟组后再启用自动策略。'}
          </p>
        ) : (
          <>
            <label className="ps-field">
              仅从这个组选择
              <select
                className="ps-input"
                value={p.setId}
                disabled={running}
                onChange={(e) => setP({ ...p, setId: e.target.value, preferredId: '', failover: false })}
              >
                <option value="">请选择虚拟组</option>
                {data.sets.map((s) => (
                  <option key={s.id} value={s.id}>
                    {s.name} ({s.members.length})
                  </option>
                ))}
              </select>
            </label>
            {p.mode === 'preferred' && (
              <label className="ps-field">
                首选节点
                <select
                  className="ps-input"
                  disabled={running}
                  value={p.preferredId}
                  onChange={(e) => setP({ ...p, preferredId: e.target.value })}
                >
                  <option value="">请选择组内节点</option>
                  {selectable.map((n) => (
                    <option key={n.proxyId} value={n.proxyId}>
                      {n.proxyName}
                    </option>
                  ))}
                </select>
              </label>
            )}
            <p className="ps-sub">
              {p.mode === 'preferred'
                ? '始终以首选节点启动。'
                : p.mode === 'latency'
                  ? '使用组内最近一次测速成功且延迟最低的节点。请先测速。'
                  : '每次新启动时按组内顺序轮换，跳过最近测速失败的节点。组内共享轮换进度。'}
              订阅已移除的节点不参与自动选择。没有符合条件的节点时停止启动。
            </p>
            <section className="ps-panel">
              <label className="ps-check">
                <input
                  type="checkbox"
                  checked={p.failover}
                  disabled={running || (!p.failover && selectable.length < 2)}
                  onChange={(e) => setP({ ...p, failover: e.target.checked })}
                />
                允许运行时故障切换
              </label>
              <p className="ps-sub">
                仅本次控制器启动的实例参与，每 5 分钟检测一次。连续失败 3 次且同组另一节点检测成功时切换，冷却
                10 分钟。需要至少两个可选节点，切换会改变出口 IP。
              </p>
            </section>
          </>
        )}
        {running && (
          <p className="ps-note ps-warn">请先停止此实例再更改自动策略。运行中可以手动选择固定节点。</p>
        )}
      </div>
    </Modal>
  )
}
