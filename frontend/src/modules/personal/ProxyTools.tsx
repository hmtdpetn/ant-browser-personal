import { useEffect, useState } from 'react'
import { FolderPlus, Layers, Pencil, Server, Trash2 } from 'lucide-react'
import { Button, ConfirmModal, Modal, toast } from '../../shared/components'
import type { BrowserProxy } from '../browser/types'
import { dateTime, local, problem, type DNS, type Missing, type ProxySet } from './api'

interface Props {
  sets: ProxySet[]
  nodes: BrowserProxy[]
  selected: Set<string>
  filter: string
  missing: number
  onFilter: (id: string) => void
  onRefresh: () => Promise<void>
}
export function ProxyTools({ sets, nodes, selected, filter, missing, onFilter, onRefresh }: Props) {
  const current = sets.find((s) => s.id === filter)
  const [editing, setEditing] = useState<ProxySet>()
  const [remove, setRemove] = useState(false)
  const [clean, setClean] = useState(false)
  const [dns, setDNS] = useState<DNS>()
  const choices = nodes.filter(
    (n) => n.proxyId !== '__direct__' && n.proxyConfig.trim().toLowerCase() !== 'direct://',
  )
  const highlighted = choices.filter((n) => selected.has(n.proxyId)).map((n) => n.proxyId)
  const create = () => setEditing({ id: '', name: '', members: highlighted })
  return (
    <>
      <div className="ps-bar ps-card px-3 py-2">
        <div className="ps-actions flex-wrap">
          <span className="ps-actions ps-strong">
            <Layers size={16} className="text-[var(--color-accent)]" />
            虚拟组
          </span>
          <select
            className="ps-input"
            style={{ width: 172, height: 32 }}
            aria-label="按虚拟组筛选"
            value={current?.id || ''}
            onChange={(e) => onFilter(e.target.value)}
          >
            <option value="">全部节点</option>
            {sets.map((s) => (
              <option key={s.id} value={s.id}>
                {s.name} ({s.members.length})
              </option>
            ))}
          </select>
          {current && (
            <>
              <Button size="sm" variant="ghost" onClick={() => setEditing(current)}>
                <Pencil size={14} />
                编辑
              </Button>
              <Button
                size="sm"
                variant="ghost"
                title="删除虚拟组"
                aria-label="删除虚拟组"
                onClick={() => setRemove(true)}
              >
                <Trash2 size={14} />
              </Button>
            </>
          )}
          <Button size="sm" variant="secondary" onClick={create}>
            <FolderPlus size={15} />
            {highlighted.length ? `用所选 ${highlighted.length} 个新建` : '新建组'}
          </Button>
          {highlighted.length > 0 && sets.length > 0 && (
            <select
              className="ps-input"
              style={{ width: 130, height: 32 }}
              aria-label="添加到虚拟组"
              value=""
              onChange={(e) => {
                const s = sets.find((v) => v.id === e.target.value)
                if (s) setEditing({ ...s, members: Array.from(new Set([...s.members, ...highlighted])) })
              }}
            >
              <option value="">添加到组…</option>
              {sets.map((s) => (
                <option key={s.id} value={s.id}>
                  {s.name}
                </option>
              ))}
            </select>
          )}
        </div>
        <div className="ps-actions">
          <Button size="sm" variant="ghost" onClick={() => setClean(true)}>
            订阅移除项{missing ? ` (${missing})` : ''}
          </Button>
          <Button
            size="sm"
            variant="ghost"
            onClick={() => void local().PersonalDNSGet().then(setDNS).catch(problem)}
          >
            <Server size={14} />
            DNS
          </Button>
        </div>
      </div>
      {editing && (
        <SetDialog
          initial={editing}
          nodes={choices}
          onClose={() => setEditing(undefined)}
          onSave={async (v) => {
            const saved = await local().PersonalSaveProxySet(v)
            await onRefresh()
            onFilter(saved.id)
            toast.success('虚拟组已保存，原有分类和实例绑定保持不变')
            setEditing(undefined)
          }}
        />
      )}
      <ConfirmModal
        open={remove && !!current}
        title="删除虚拟组"
        content={`仅删除“${current?.name || ''}”的分组信息，保留全部代理节点。`}
        confirmText="删除组"
        cancelText="取消"
        onClose={() => setRemove(false)}
        danger
        onConfirm={() => {
          if (current)
            void local()
              .PersonalDeleteProxySet(current.id)
              .then(async () => {
                onFilter('')
                await onRefresh()
                toast.success('虚拟组已删除')
              })
              .catch(problem)
        }}
      />
      {clean && <MissingDialog onClose={() => setClean(false)} onRefresh={onRefresh} />}
      {dns && (
        <Modal
          open
          onClose={() => setDNS(undefined)}
          title="连接器 DNS"
          width="520px"
          footer={
            <>
              <Button variant="secondary" onClick={() => setDNS(undefined)}>
                取消
              </Button>
              <Button
                onClick={() =>
                  void local()
                    .PersonalDNSSave(dns)
                    .then(() => {
                      setDNS(undefined)
                      toast.success('新设置对后续连接生效')
                    })
                    .catch(problem)
                }
              >
                保存
              </Button>
            </>
          }
        >
          <div className="personal-dialog">
            <label className="ps-field">
              解析器来源
              <select
                className="ps-input"
                value={dns.mode}
                onChange={(e) => setDNS({ ...dns, mode: e.target.value as DNS['mode'] })}
              >
                <option value="node">沿用节点设置（推荐）</option>
                <option value="default">使用连接器默认值</option>
                <option value="custom">统一指定解析器</option>
              </select>
            </label>
            {dns.mode === 'custom' && (
              <label className="ps-field">
                DNS 服务器 IP 地址
                <input
                  className="ps-input"
                  placeholder="IPv4 或 IPv6"
                  value={dns.address}
                  onChange={(e) => setDNS({ ...dns, address: e.target.value })}
                />
              </label>
            )}
            <p className="ps-note">
              仅作用于新建的 Xray、sing-box 和 Mihomo 连接。不修改系统 DNS，不改写原节点。直接连接和原生 HTTP
              / SOCKS 代理不受影响。
            </p>
          </div>
        </Modal>
      )}
    </>
  )
}

function SetDialog({
  initial,
  nodes,
  onClose,
  onSave,
}: {
  initial: ProxySet
  nodes: BrowserProxy[]
  onClose: () => void
  onSave: (v: ProxySet) => Promise<void>
}) {
  const [name, setName] = useState(initial.name)
  const [ids, setIds] = useState(new Set(initial.members))
  const [q, setQ] = useState('')
  const [group, setGroup] = useState('*')
  const [only, setOnly] = useState(false)
  const [saving, setSaving] = useState(false)
  const filtered = nodes.filter(
    (n) =>
      (group === '*' || (n.groupName || '') === group) &&
      (!only || ids.has(n.proxyId)) &&
      [n.proxyName, n.groupName].join(' ').toLowerCase().includes(q.trim().toLowerCase()),
  )
  const toggle = (list: string[], value: boolean) => {
    const next = new Set(ids)
    list.forEach((id) => (value ? next.add(id) : next.delete(id)))
    setIds(next)
  }
  const save = async () => {
    setSaving(true)
    try {
      await onSave({ id: initial.id, name: name.trim(), members: Array.from(ids) })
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
      title={initial.id ? '编辑虚拟组' : '新建虚拟组'}
      width="700px"
      closable={!saving}
      footer={
        <>
          <Button variant="secondary" disabled={saving} onClick={onClose}>
            取消
          </Button>
          <Button loading={saving} disabled={!ids.size || !name.trim()} onClick={() => void save()}>
            保存 {ids.size} 个节点
          </Button>
        </>
      }
    >
      <div className="personal-dialog">
        <label className="ps-field">
          组名
          <input
            className="ps-input"
            maxLength={64}
            placeholder="例如 美国节点"
            value={name}
            onChange={(e) => setName(e.target.value)}
          />
        </label>
        <div className="ps-actions">
          <input
            className="ps-input flex-1"
            value={q}
            onChange={(e) => setQ(e.target.value)}
            placeholder="搜索节点名称或分类"
          />
          <select
            aria-label="原有分类"
            className="ps-input"
            style={{ width: 160 }}
            value={group}
            onChange={(e) => setGroup(e.target.value)}
          >
            <option value="*">所有分类</option>
            {Array.from(new Set(nodes.map((n) => n.groupName || ''))).map((g) => (
              <option key={g} value={g}>
                {g || '未分类'}
              </option>
            ))}
          </select>
          <label className="ps-check">
            <input type="checkbox" checked={only} onChange={(e) => setOnly(e.target.checked)} />
            仅已选
          </label>
        </div>
        <div className="ps-bar">
          <span className="ps-sub">
            找到 {filtered.length} 个 · 已选 {ids.size} 个
          </span>
          <div className="ps-actions">
            <Button
              variant="ghost"
              size="sm"
              onClick={() =>
                toggle(
                  filtered.map((n) => n.proxyId),
                  true,
                )
              }
            >
              全选当前结果
            </Button>
            <Button
              variant="ghost"
              size="sm"
              onClick={() =>
                toggle(
                  filtered.map((n) => n.proxyId),
                  false,
                )
              }
            >
              移出当前结果
            </Button>
          </div>
        </div>
        <div className="ps-list">
          {filtered.map((n) => (
            <label key={n.proxyId}>
              <input
                type="checkbox"
                checked={ids.has(n.proxyId)}
                onChange={(e) => toggle([n.proxyId], e.target.checked)}
              />
              <span className="flex-1 truncate" title={n.proxyName}>
                {n.proxyName}
              </span>
              <span className="ps-badge">{n.groupName || '未分类'}</span>
              <span className="ps-sub w-16 text-right">
                {n.lastTestOk ? `${n.lastLatencyMs} ms` : n.lastTestedAt ? '未通过' : '未测速'}
              </span>
            </label>
          ))}
          {!filtered.length && <div className="ps-empty">未找到匹配节点</div>}
        </div>
        <p className="ps-sub">
          可跨订阅收藏，同一节点可加入多个组。保存后在实例的代理选择器里按组查找，不自动切换出口。
        </p>
      </div>
    </Modal>
  )
}

function MissingDialog({ onClose, onRefresh }: { onClose: () => void; onRefresh: () => Promise<void> }) {
  const [list, setList] = useState<Missing[]>()
  const [selected, setSelected] = useState<string[]>([])
  const [review, setReview] = useState(false)
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState('')
  useEffect(() => {
    void local()
      .PersonalMissingNodes()
      .then(setList)
      .catch((e) => setError(String(e)))
  }, [])
  const rows = (list || []).filter((n) => !review || selected.includes(n.id))
  const clean = async () => {
    setBusy(true)
    try {
      const count = await local().PersonalCleanMissing(rows)
      await onRefresh()
      toast.success(`已清理 ${count} 个节点，操作前已备份数据库`)
      onClose()
    } catch (e) {
      problem(e)
      onClose()
    } finally {
      setBusy(false)
    }
  }
  return (
    <Modal
      open
      width="680px"
      title={review ? '确认删除所选节点' : '订阅移除项'}
      closable={!busy}
      onClose={onClose}
      footer={
        <>
          <Button variant="secondary" disabled={busy} onClick={() => (review ? setReview(false) : onClose())}>
            {review ? '返回' : '关闭'}
          </Button>
          <Button
            variant={review ? 'danger' : 'primary'}
            disabled={!selected.length}
            loading={busy}
            onClick={() => (review ? void clean() : setReview(true))}
          >
            {review ? '备份后删除' : `预览清理 (${selected.length})`}
          </Button>
        </>
      }
    >
      <div className="personal-dialog">
        <p className={review ? 'ps-note ps-warn' : 'ps-note'}>
          {review
            ? '将删除下列节点。操作前再次核对订阅和引用，若已变化则取消整次操作。'
            : '只显示成功刷新后在原订阅中消失的节点。测速超时和订阅失败不会列入，也不会自动删除。'}
        </p>
        {!review && !!list?.length && (
          <div className="ps-bar">
            <span className="ps-sub">有引用的节点不能清理</span>
            <Button
              size="sm"
              variant="secondary"
              onClick={() => setSelected(list.filter((n) => !n.protected).map((n) => n.id))}
            >
              选中未引用项
            </Button>
          </div>
        )}
        <div className="ps-list">
          {rows.map((n) => (
            <label key={n.id}>
              {!review && (
                <input
                  type="checkbox"
                  disabled={!!n.protected}
                  checked={selected.includes(n.id)}
                  onChange={(e) =>
                    setSelected(e.target.checked ? [...selected, n.id] : selected.filter((id) => id !== n.id))
                  }
                />
              )}
              <div className="min-w-0 flex-1">
                <div className="truncate">{n.name}</div>
                <div className="ps-sub">
                  {n.group || '未分类'} · {dateTime(n.since)} 起未见
                </div>
              </div>
              {n.protected && <span className="ps-badge">{n.protected}</span>}
            </label>
          ))}
          {!rows.length && (
            <div className="ps-empty">{error || (list ? '没有待确认的订阅节点' : '读取中…')}</div>
          )}
        </div>
      </div>
    </Modal>
  )
}
