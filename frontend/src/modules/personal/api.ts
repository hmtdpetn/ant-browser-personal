import { useCallback, useEffect, useState } from 'react'
import { EventsOn } from '../../wailsjs/runtime/runtime'
import { toast } from '../../shared/components'
import { getGoApp } from '../browser/api/runtime'

export type BackupKind = 'light' | 'full' | 'profiles'
export interface Plan {
  directory: string
  daily: boolean
  dailyTime: string
  everyDays: number
  weekly: boolean
  weekday: number
  weeklyTime: string
  profileIds: string[]
  keepLight: number
  keepFull: number
  maxGB: number
}
export interface Archive {
  id: string
  kind: BackupKind | 'invalid'
  name: string
  count: number
  size: number
  files: number
  automatic: boolean
  createdAt: string
  appVersion: string
}
export interface History {
  problem?: string
  plan: Plan
  records: Archive[]
  lastLight: string
  lastFull: string
  active: string
  pending: string
}
export interface RestoreRow {
  id: string
  name: string
  hasData: boolean
  conflict: boolean
  canReplace: boolean
}
export interface Preview {
  record: Archive
  token: string
  rows: RestoreRow[]
  canRestoreAll: boolean
}
export interface Choice {
  id: string
  name: string
  action: 'skip' | 'copy' | 'replace'
}
export interface InboxItem {
  id: number
  category: string
  level: string
  title: string
  detail: string
  destination: string
  createdAt: string
  seen: boolean
}
export interface Limits {
  maxRunning: number
  intervalMs: number
}
export interface Queue {
  limits: Limits
  occupied: number
  waiting: string[]
}
export interface Update {
  port: number
  current: string
  latest: string
  available: boolean
  supported: boolean
  checkOnStart: boolean
  checked: string
  page: string
  size: number
}
export interface ProxySet {
  id: string
  name: string
  members: string[]
}
export interface Policy {
  profileId: string
  setId: string
  mode: 'fixed' | 'preferred' | 'latency' | 'roundRobin'
  preferredId: string
  failover: boolean
}
export interface ProxyChoices {
  active?: Record<string, string>
  sets: ProxySet[]
  policies: Policy[]
  missing: string[]
}
export interface DNS {
  mode: 'node' | 'default' | 'custom'
  address: string
}
export interface Missing {
  id: string
  name: string
  group: string
  since: string
  protected: string
}
export interface Scope {
  extensionId: string
  mode: 'legacy' | 'all' | 'only' | 'except'
  profiles: string[]
  assigned: string[]
}

interface PersonalApp {
  LocalBackupHistory(): Promise<History>
  LocalBackupChooseDirectory(): Promise<string>
  LocalBackupSavePlan(plan: Plan): Promise<void>
  LocalBackupCreate(kind: BackupKind, profiles: string[]): Promise<Archive>
  LocalBackupPickArchive(): Promise<string>
  LocalBackupPreview(id: string): Promise<Preview>
  LocalBackupVerify(id: string): Promise<Archive>
  LocalBackupRestore(id: string, token: string, all: boolean, choices: Choice[]): Promise<string>
  LocalBackupCancelRestore(): Promise<void>
  InboxList(): Promise<InboxItem[]>
  InboxMarkRead(id: number): Promise<void>
  InboxClear(): Promise<void>
  RuntimeQueue(): Promise<Queue>
  RuntimeSaveLimits(limits: Limits): Promise<void>
  RuntimeCancelLaunch(id: string): Promise<boolean>
  PersonalUpdatePort(port: number): Promise<void>
  PersonalUpdateStatus(): Promise<Update>
  PersonalUpdateOnStart(enabled: boolean): Promise<void>
  PersonalUpdateCheck(): Promise<Update>
  PersonalUpdateCancel(): Promise<boolean>
  PersonalUpdateInstall(version: string): Promise<void>
  PersonalProxyChoices(): Promise<ProxyChoices>
  PersonalSaveProxySet(set: ProxySet): Promise<ProxySet>
  PersonalDeleteProxySet(id: string): Promise<void>
  PersonalSaveProxyPolicy(policy: Policy): Promise<void>
  PersonalMissingNodes(): Promise<Missing[]>
  PersonalCleanMissing(selection: Missing[]): Promise<number>
  PersonalDNSGet(): Promise<DNS>
  PersonalDNSSave(dns: DNS): Promise<void>
  PersonalExtensionScopes(): Promise<Scope[]>
  PersonalExtensionAssign(id: string, mode: Scope['mode'], profiles: string[]): Promise<void>
}

export function local(): PersonalApp {
  const app = getGoApp()
  if (!app) throw new Error('请在个人版控制器中使用此功能')
  return app
}
export function listen<T>(name: string, handle: (value: T) => void) {
  if (typeof window === 'undefined' || !(window as any).runtime?.EventsOnMultiple) return
  return EventsOn(name, handle)
}
export function problem(e: unknown) {
  toast.error(e instanceof Error ? e.message : String(e || '操作未完成'))
}
export function dateTime(s: string) {
  if (!s || !Number.isFinite(Date.parse(s))) return '暂无记录'
  return new Date(s).toLocaleString('zh-CN', {
    hour12: false,
    year: 'numeric',
    month: '2-digit',
    day: '2-digit',
    hour: '2-digit',
    minute: '2-digit',
  })
}
export function readableSize(bytes: number) {
  if (bytes < 1024) return bytes + ' B'
  const power = Math.min(4, Math.floor(Math.log(bytes) / Math.log(1024)))
  return (bytes / 1024 ** power).toFixed(power > 1 ? 1 : 0) + ' ' + ['B', 'KiB', 'MiB', 'GiB', 'TiB'][power]
}

export function useInbox() {
  const [items, setItems] = useState<InboxItem[]>([])
  const reload = useCallback(async () => {
    if (getGoApp()?.InboxList) setItems((await local().InboxList()) || [])
  }, [])
  useEffect(() => {
    const refresh = () => {
      void reload().catch(problem)
    }
    refresh()
    return listen('personal:inbox', refresh)
  }, [reload])
  return { items, reload, unread: items.filter((item) => !item.seen).length }
}
export function useChoices() {
  const [data, setData] = useState<ProxyChoices>({ sets: [], policies: [], missing: [] })
  const reload = useCallback(async () => {
    if (getGoApp()?.PersonalProxyChoices) setData(await local().PersonalProxyChoices())
  }, [])
  useEffect(() => {
    const refresh = () => {
      void reload().catch(problem)
    }
    refresh()
    return listen('personal:proxies', refresh)
  }, [reload])
  return { ...data, reload }
}
