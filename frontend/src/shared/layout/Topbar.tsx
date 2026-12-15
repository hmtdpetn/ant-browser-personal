import { Bell, Settings } from 'lucide-react'
import { Link, useLocation } from 'react-router-dom'
import { useNotificationStore } from '../../store/notificationStore'
import { useInbox } from '../../modules/personal/api'

export function Topbar() {
  const { unread } = useInbox()
  const errors = useNotificationStore((s) => s.notifications.filter((n) => !n.read).length)
  const count = errors + unread
  const location = useLocation()
  const style =
    'relative flex items-center justify-center w-9 h-9 rounded-lg hover:bg-[var(--color-accent-muted)] text-[var(--color-text-secondary)]'
  return (
    <header className="h-14 shrink-0 bg-[var(--color-bg-surface)] border-b border-[var(--color-border-default)] px-4 flex items-center justify-end gap-1">
      <Link
        to="/maintenance/inbox"
        aria-label={`通知中心，${count} 条未读`}
        title="通知中心"
        className={style}
        aria-current={location.pathname === '/maintenance/inbox' ? 'page' : undefined}
      >
        <Bell size={17} />
        {count > 0 && (
          <span className="absolute -right-1 -top-0.5 rounded-full min-w-[17px] h-[17px] px-1 text-center text-[10px] leading-[17px] font-medium bg-[var(--color-error)] text-white">
            {count > 99 ? '99+' : count}
          </span>
        )}
      </Link>
      <Link to="/settings" className={style} title="系统设置" aria-label="系统设置">
        <Settings size={17} />
      </Link>
    </header>
  )
}
