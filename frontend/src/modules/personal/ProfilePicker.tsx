import { useEffect, useMemo, useState } from 'react'
import { Button } from '../../shared/components'
import { fetchGroups } from '../browser/api/groups'
import type { BrowserProfile, BrowserGroup } from '../browser/types'
import { problem } from './api'

interface Props {
  profiles: BrowserProfile[]
  selected: string[]
  onChange: (ids: string[]) => void
  assigned?: string[]
}
export function ProfilePicker({ profiles, selected, onChange, assigned }: Props) {
  const [q, setQ] = useState('')
  const [group, setGroup] = useState('*')
  const [assignedOnly, setAssignedOnly] = useState(false)
  const [groups, setGroups] = useState<BrowserGroup[]>([])
  useEffect(() => {
    void fetchGroups().then(setGroups).catch(problem)
  }, [])
  const picked = useMemo(() => new Set(selected), [selected])
  const active = useMemo(() => new Set(assigned), [assigned])
  const byId = useMemo(() => new Map(groups.map((g) => [g.groupId, g.groupName])), [groups])
  const visible = profiles.filter(
    (p) =>
      (group === '*' || group === (p.groupId || '')) &&
      (!assignedOnly || active.has(p.profileId)) &&
      [p.profileName, p.profileId, ...(p.tags || [])]
        .join(' ')
        .toLowerCase()
        .includes(q.trim().toLowerCase()),
  )
  const toggle = (ids: string[], checked: boolean) => {
    const next = new Set(picked)
    ids.forEach((id) => (checked ? next.add(id) : next.delete(id)))
    onChange(Array.from(next))
  }
  return (
    <div className="grid gap-2 min-w-0">
      <div className="ps-actions">
        <input
          className="ps-input flex-1"
          aria-label="搜索实例"
          placeholder="搜索实例、标签或编号"
          value={q}
          onChange={(e) => setQ(e.target.value)}
        />
        <select
          className="ps-input"
          style={{ width: 150 }}
          aria-label="按分组筛选"
          value={group}
          onChange={(e) => setGroup(e.target.value)}
        >
          <option value="*">全部分组</option>
          {groups.map((g) => (
            <option key={g.groupId} value={g.groupId}>
              {g.groupName}
            </option>
          ))}
          <option value="">未分组</option>
        </select>
        {assigned && (
          <label className="ps-check">
            <input
              type="checkbox"
              checked={assignedOnly}
              onChange={(e) => setAssignedOnly(e.target.checked)}
            />
            仅看已分配
          </label>
        )}
      </div>
      <div className="ps-bar">
        <span className="ps-sub">
          已选 {picked.size} / {profiles.length} 个实例
        </span>
        <div className="ps-actions">
          <Button
            size="sm"
            variant="ghost"
            onClick={() =>
              toggle(
                visible.map((p) => p.profileId),
                true,
              )
            }
          >
            全选当前结果
          </Button>
          <Button
            size="sm"
            variant="ghost"
            onClick={() =>
              toggle(
                visible.map((p) => p.profileId),
                false,
              )
            }
          >
            取消当前选择
          </Button>
        </div>
      </div>
      <div className="ps-list">
        {visible.map((p) => (
          <label key={p.profileId}>
            <input
              type="checkbox"
              checked={picked.has(p.profileId)}
              onChange={(e) => toggle([p.profileId], e.target.checked)}
            />
            <span className="flex-1 truncate" title={p.profileName}>
              {p.profileName}
            </span>
            {active.has(p.profileId) && <span className="ps-sub ps-good">已分配</span>}
            {p.running && <span className="ps-sub">运行中</span>}
            <span className="ps-badge max-w-[150px] truncate">{byId.get(p.groupId || '') || '未分组'}</span>
          </label>
        ))}
        {!visible.length && <p className="ps-empty">没有符合条件的实例</p>}
      </div>
    </div>
  )
}
