import { useState } from 'react'
import { Link } from 'react-router-dom'
import { AlertCircle, ArrowUpRight, Bell, Check, CheckCheck, CheckCircle2, Info, Trash2 } from 'lucide-react'
import { Button, ConfirmModal } from '../../shared/components'
import { useNotificationStore } from '../../store/notificationStore'
import { local, dateTime, problem, useInbox } from './api'

const categories: Record<string, string> = {
  backup: '备份',
  proxy: '代理',
  browser: '浏览器',
  update: '版本更新',
  operation: '操作异常',
}
const allowed = new Set([
  '/browser/list',
  '/browser/proxy-pool',
  '/maintenance/backups',
  '/maintenance/system',
  '/browser/cores',
])
export function InboxPage() {
  const { items, reload } = useInbox()
  const legacy = useNotificationStore()
  const [filter, setFilter] = useState('all')
  const [category, setCategory] = useState('')
  const [confirm, setConfirm] = useState(false)
  const combined = [
    ...items.map((i) => ({ ...i, key: 'local-' + i.id, legacyId: '' })),
    ...legacy.notifications.map((i) => ({
      key: 'ui-' + i.id,
      id: 0,
      legacyId: i.id,
      title: i.title,
      detail: i.message,
      category: 'operation',
      level: i.type,
      destination: '',
      createdAt: i.time,
      seen: i.read,
    })),
  ].sort((a, b) => Date.parse(b.createdAt) - Date.parse(a.createdAt))
  const unread = combined.filter((i) => !i.seen).length
  const visible = combined.filter(
    (i) => (filter === 'all' || !i.seen) && (!category || i.category === category),
  )
  const read = async (id: number, legacyId = '') => {
    try {
      if (legacyId) {
        legacy.markAsRead(legacyId)
        return
      }
      await local().InboxMarkRead(id)
      if (!id) legacy.markAllAsRead()
      await reload()
    } catch (e) {
      problem(e)
    }
  }
  const clear = async () => {
    try {
      await local().InboxClear()
      legacy.clearNotifications()
      await reload()
    } catch (e) {
      problem(e)
    }
  }
  return (
    <div className="personal">
      <div className="ps-bar">
        <div>
          <h1>通知中心</h1>
          <p className="ps-support">{unread ? `还有 ${unread} 条未读消息` : '所有消息均已读'}</p>
        </div>
        <div className="ps-actions">
          <Button disabled={!unread} variant="secondary" onClick={() => void read(0)}>
            <CheckCheck size={16} />
            全部已读
          </Button>
          <Button disabled={!combined.length} variant="ghost" onClick={() => setConfirm(true)}>
            <Trash2 size={15} />
            清空
          </Button>
        </div>
      </div>
      <section className="ps-card">
        <header className="ps-bar">
          <div className="ps-tabs">
            <button className="ps-tab" aria-pressed={filter === 'all'} onClick={() => setFilter('all')}>
              全部 {combined.length}
            </button>
            <button className="ps-tab" aria-pressed={filter === 'unread'} onClick={() => setFilter('unread')}>
              未读 {unread}
            </button>
          </div>
          <select
            aria-label="筛选通知类型"
            className="ps-input"
            style={{ width: 150 }}
            value={category}
            onChange={(e) => setCategory(e.target.value)}
          >
            <option value="">所有类型</option>
            {Object.entries(categories).map(([key, label]) => (
              <option key={key} value={key}>
                {label}
              </option>
            ))}
          </select>
        </header>
        {!visible.length && (
          <div className="ps-empty">
            <Bell size={28} strokeWidth={1.5} />
            <span className="ps-strong">暂无{filter === 'unread' ? '未读' : ''}消息</span>
          </div>
        )}
        {visible.map((item) => {
          const Icon =
            item.level === 'success'
              ? CheckCircle2
              : ['warning', 'error'].includes(item.level)
                ? AlertCircle
                : Info
          return (
            <div className="ps-row" key={item.key}>
              <div className="flex gap-3 min-w-0 flex-1">
                <Icon
                  size={19}
                  className={`shrink-0 mt-0.5 ${item.level === 'success' ? 'ps-good' : item.level === 'error' ? 'ps-error' : item.level === 'warning' ? 'text-amber-500' : 'text-[var(--color-accent)]'}`}
                />
                <div className="min-w-0">
                  <div className="ps-actions flex-wrap">
                    <span className={item.seen ? 'ps-support' : 'ps-strong'}>{item.title}</span>
                    {!item.seen && <i className="h-2 w-2 rounded-full bg-[var(--color-accent)]" />}
                    <span className="ps-badge">{categories[item.category] || '系统'}</span>
                    <time className="ps-sub">{dateTime(item.createdAt)}</time>
                  </div>
                  <p className="ps-support mt-1">{item.detail}</p>
                </div>
              </div>
              <div className="ps-actions">
                {!item.seen && (
                  <Button size="sm" variant="ghost" onClick={() => void read(item.id, item.legacyId)}>
                    <Check size={14} />
                    已读
                  </Button>
                )}
                {allowed.has(item.destination) && (
                  <Link
                    className="ps-actions text-xs text-[var(--color-accent)]"
                    to={item.destination}
                    onClick={() => {
                      if (!item.seen) void read(item.id, item.legacyId)
                    }}
                  >
                    查看
                    <ArrowUpRight size={14} />
                  </Link>
                )}
              </div>
            </div>
          )
        })}
      </section>
      <ConfirmModal
        open={confirm}
        onClose={() => setConfirm(false)}
        onConfirm={() => void clear()}
        title="清空通知记录"
        content="这会清空所有类型的通知，备份文件和实例记录不受影响。"
        danger
        confirmText="清空"
        cancelText="取消"
      />
    </div>
  )
}
