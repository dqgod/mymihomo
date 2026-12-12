import { activeConnections, connectionAccessor, disconnectById } from '@/assembly/connections'
import { driver } from '@/assembly/driver'
import { GLOBAL, IPV6_TEST_URL, NOT_CONNECTED, PROXY_TYPE } from '@/constant'
import { notifyRequestError } from '@/helper/request-error'
import { automaticDisconnection, iconReflectList, IPv6test } from '@/store/settings'
import { activeBackend } from '@/store/setup'
import type { Backend, Proxy, ProxyProvider } from '@/types'
import { last } from 'lodash'
import { initSmartWeights } from './smart'
import { IPv6Map, proxyGroupList, proxyMap, proxyProviederList } from './state'

const getIPv6FromExtra = (proxy: Proxy) => {
  const ipv6History = proxy.extra?.[IPV6_TEST_URL]?.history

  return (last(ipv6History)?.delay ?? NOT_CONNECTED) > NOT_CONNECTED
}

type Nodes = Record<string, Proxy>

const REUSE_WINDOW_MS = 2000
let pending: { backend: Backend; request: Promise<void> } | undefined
let lastLoaded: { backend: Backend; time: number } | undefined

function prepareNodes(nodes: Nodes) {
  const icons = new Map(iconReflectList.value.map((item) => [item.name, item.icon]))
  for (const [name, proxy] of Object.entries(nodes)) {
    const icon = icons.get(name)
    if (icon) proxy.icon = icon
    if (IPv6test.value && getIPv6FromExtra(proxy)) IPv6Map.value[name] = true
  }
}

function providerNodes(providers: ProxyProvider[]) {
  const extra: Nodes = {}
  for (const provider of providers) {
    for (const proxy of provider.proxies) {
      proxy['provider-name'] ||= provider.name
      extra[proxy.name] = proxy
    }
  }
  prepareNodes(extra)
  return extra
}

let previousProviders: { backend: Backend; nodes: Nodes } | undefined

function publishNodes(proxies: Nodes, backend: Backend) {
  prepareNodes(proxies)
  // Retain provider-only nodes during a refresh until their replacement arrives.
  if (previousProviders?.backend !== backend) {
    previousProviders = undefined
    proxyProviederList.value = []
  }
  proxyMap.value = { ...previousProviders?.nodes, ...proxies }
  const sortIndex = proxies[GLOBAL]?.all ?? []
  proxyGroupList.value = Object.values(proxies)
    .filter((proxy) => proxy.all?.length && proxy.name !== GLOBAL)
    .sort((prev, next) => {
      const prevIndex = sortIndex.indexOf(prev.name)
      const nextIndex = sortIndex.indexOf(next.name)

      if (prevIndex === -1 && nextIndex === -1) {
        return 0
      }
      if (prevIndex === -1) {
        return 1
      }
      if (nextIndex === -1) {
        return -1
      }
      return prevIndex - nextIndex
    })
    .map((proxy) => proxy.name)

  if (Object.values(proxies).some((proxy) => proxy.type.toLowerCase() === PROXY_TYPE.Smart)) {
    initSmartWeights()
  }
}

// Session start, mounting the proxy page and returning to the tab can coincide.
// Explicit refreshes after a write always supersede any older read.
export const ensureProxies = async () => {
  const backend = activeBackend.value
  if (!backend) return
  if (pending?.backend === backend) return pending.request
  if (lastLoaded?.backend === backend && Date.now() - lastLoaded.time < REUSE_WINDOW_MS) return
  return fetchProxies()
}

export const fetchProxies = async () => {
  const backend = activeBackend.value
  if (!backend) return
  lastLoaded = undefined
  const current = () => pending?.request === request && activeBackend.value === backend
  let nodesPublished = false
  const request = driver()
    .proxies.fetch((nodes) => {
      if (!current()) return
      publishNodes(nodes, backend)
      nodesPublished = true
    })
    .then(({ proxies, providers }) => {
      if (!current()) return
      if (!nodesPublished) publishNodes(proxies, backend)
      const extra = providerNodes(providers)
      if (previousProviders || Object.keys(extra).length) {
        proxyMap.value = { ...extra, ...proxies }
      }
      previousProviders = providers.length ? { backend, nodes: extra } : undefined
      proxyProviederList.value = providers
      lastLoaded = { backend, time: Date.now() }
    })
    .finally(() => {
      if (pending?.request === request) pending = undefined
    })
  pending = { backend, request }
  return request
}

export const handlerProxySelect = async (proxyGroupName: string, proxyName: string) => {
  try {
    const proxyGroup = proxyMap.value[proxyGroupName]

    if (proxyGroup.type.toLowerCase() === PROXY_TYPE.LoadBalance) return
    if (proxyGroup.now === proxyName) {
      await fetchProxies()
      if (proxyGroup.now === proxyName) return
    }

    await driver().proxies.select(proxyGroupName, proxyName)
    proxyMap.value[proxyGroupName].now = proxyName

    if (automaticDisconnection.value) {
      activeConnections.value
        .filter((c) => connectionAccessor().chains(c).includes(proxyGroupName))
        .forEach((c) => disconnectById(c.id).catch(() => {}))
    }
    fetchProxies()
  } catch (e) {
    notifyRequestError(e)
  }
}

export const updateProxyProvider = (name: string) => driver().proxies.updateProvider(name)

export const proxyProviderHealthCheck = (name: string) => driver().proxies.healthCheckProvider(name)

export const fetchSmartWeights = () => driver().proxies.fetchSmartWeights()

export const flushSmartGroupWeights = () => driver().proxies.flushSmartWeights()
