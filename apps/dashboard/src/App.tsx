import React, { useEffect, useMemo, useState } from 'react'

type Summary = { requests: number; prompt_tokens: number; completion_tokens: number; total_tokens: number; estimated_cost_minor_units: number; priced_requests: number; unpriced_requests: number }
type Project = { id: string; name: string; created_at: string }
type KeyInfo = { id: string; project_id: string; name: string; prefix: string; created_at: string; revoked_at?: string; expires_at?: string }
type Credential = { id: string; project_id: string; provider: string; name: string; key_version: string; created_at: string; updated_at: string; revoked_at?: string }
type Audit = { id: string; actor_type: string; actor_id: string; action: string; target_type: string; target_id: string; project_id: string; metadata_json: string; created_at: string }
type UsageRow = { request_id: string; project_id: string; provider: string; model: string; prompt_tokens: number; completion_tokens: number; total_tokens: number; estimated_cost_minor_units: number; cost_known: boolean; currency: string; outcome: string; simulated: boolean; created_at: string }

const tabs = ['Overview', 'Projects', 'Keys', 'Credentials', 'Usage', 'Traces', 'Audit'] as const
type Tab = typeof tabs[number]

class ApiError extends Error {
  status: number
  constructor(message: string, status: number) {
    super(message)
    this.name = 'ApiError'
    this.status = status
  }
}

async function api<T>(path: string, opts: RequestInit = {}, token?: string): Promise<T> {
  const headers = new Headers(opts.headers || {})
  if (!headers.has('Content-Type') && opts.body) headers.set('Content-Type', 'application/json')
  if (token) headers.set('Authorization', `Bearer ${token}`)
  const res = await fetch(path, { ...opts, headers })
  const text = await res.text()
  let data: any = null
  try { data = text ? JSON.parse(text) : null } catch { data = text }
  if (!res.ok) {
    const msg = data?.error?.message || data?.message || `HTTP ${res.status}`
    throw new ApiError(msg, res.status)
  }
  return data as T
}

function fmtDate(s?: string) { return s ? s.replace('T', ' ').replace('Z', ' UTC') : '-' }
function badge(ok: boolean, yes = 'active', no = 'revoked') {
  return <span className={`px-2 py-0.5 rounded text-xs ${ok ? 'bg-emerald-900 text-emerald-200' : 'bg-rose-900 text-rose-200'}`}>{ok ? yes : no}</span>
}

export function App() {
  const [tab, setTab] = useState<Tab>('Overview')
  const [token, setToken] = useState<string>(() => sessionStorage.getItem('aigw_admin_token') || '')
  const [tokenInput, setTokenInput] = useState('')
  const [msg, setMsg] = useState('')
  const [err, setErr] = useState('')
  const [health, setHealth] = useState<any>(null)
  const [summary, setSummary] = useState<Summary | null>(null)
  const [projects, setProjects] = useState<Project[]>([])
  const [keys, setKeys] = useState<KeyInfo[]>([])
  const [creds, setCreds] = useState<Credential[]>([])
  const [usage, setUsage] = useState<UsageRow[]>([])
  const [audits, setAudits] = useState<Audit[]>([])
  const [traceId, setTraceId] = useState('')
  const [trace, setTrace] = useState<any>(null)
  const [models, setModels] = useState<any[]>([])
  const [usageFilter, setUsageFilter] = useState('')
  const [usageProjectFilter, setUsageProjectFilter] = useState('')
  const [auditFilter, setAuditFilter] = useState('')
  const [usageLimit, setUsageLimit] = useState('50')
  const [auditLimit, setAuditLimit] = useState('50')
  const [newProject, setNewProject] = useState({ id: '', name: '' })
  const [newKey, setNewKey] = useState({ project_id: '', name: '', ttl_hours: '720' })
  const [newCred, setNewCred] = useState({ project_id: '', provider: '', name: '', secret: '' })
  const [createdSecret, setCreatedSecret] = useState('')

  const authed = !!token
  const canUseAdmin = useMemo(() => authed, [authed])

  function notice(m: string) { setMsg(m); setErr(''); }
  function isAuthErr(e: unknown) {
    if (e instanceof ApiError) return e.status === 401
    const m = e instanceof Error ? e.message : String(e)
    return m.includes('authentication required') || m.includes('invalid admin token') || m.includes('Unauthorized')
  }
  function fail(e: unknown) {
    if (isAuthErr(e)) { logoutLocal(); setErr('Session expired or invalid. Please log in again.'); setMsg(''); return }
    setErr(e instanceof Error ? e.message : String(e)); setMsg('')
  }

  async function refreshAll() {
    try {
      const h = await api<any>('/healthz')
      setHealth(h)
    } catch (e) { setHealth(null) }
    try {
      const m = await api<any>('/v1/models')
      setModels(m?.data || [])
    } catch { setModels([]) }
    if (!token) return
    const usageParams = new URLSearchParams({ format: 'json', limit: usageLimit || '50' })
    if (usageProjectFilter.trim()) usageParams.set('project_id', usageProjectFilter.trim())
    const results = await Promise.allSettled([
      api<{data: Project[]}>('/v1/admin/projects', {}, token),
      api<{data: KeyInfo[]}>('/v1/admin/keys', {}, token),
      api<{data: Credential[]}>('/v1/admin/credentials', {}, token),
      api<{data: UsageRow[]}>(`/v1/usage/export?${usageParams.toString()}`, {}, token),
      api<{data: Audit[]}>(`/v1/admin/audit-logs?limit=${encodeURIComponent(auditLimit||'50')}`, {}, token),
      api<Summary>('/v1/usage/summary', {}, token),
    ])
    const [p, k, c, u, a, s] = results
    if (p.status === 'fulfilled') setProjects(p.value.data || [])
    if (k.status === 'fulfilled') setKeys(k.value.data || [])
    if (c.status === 'fulfilled') setCreds(c.value.data || [])
    if (u.status === 'fulfilled') setUsage(u.value.data || [])
    if (a.status === 'fulfilled') setAudits(a.value.data || [])
    if (s.status === 'fulfilled') setSummary(s.value)
    const firstErr = results.find(r => r.status === 'rejected') as PromiseRejectedResult | undefined
    if (firstErr) {
      const msg = String((firstErr.reason as any)?.message || firstErr.reason)
      if (msg.includes('authentication') || msg.includes('401')) { logoutLocal(); setErr('Session expired or invalid. Please log in again.') ; return }
    }
  }

  useEffect(() => { refreshAll().catch(() => {}) }, [token])

  function logoutLocal() {
    sessionStorage.removeItem('aigw_admin_token')
    setToken('')
  }

  async function login(e: React.FormEvent) {
    e.preventDefault()
    setErr(''); setMsg('')
    try {
      const res = await api<{session_token: string}>('/v1/admin/login', { method: 'POST', body: JSON.stringify({ token: tokenInput }) })
      sessionStorage.setItem('aigw_admin_token', res.session_token)
      setToken(res.session_token)
      setTokenInput('')
      notice('Logged in.')
    } catch (e) { fail(e) }
  }

  async function logout() {
    try { if (token) await api('/v1/admin/logout', { method: 'POST' }, token) } catch {}
    logoutLocal(); notice('Logged out.')
  }

  async function createProject(e: React.FormEvent) {
    e.preventDefault()
    try {
      await api('/v1/admin/projects', { method: 'POST', body: JSON.stringify(newProject) }, token)
      setNewProject({ id: '', name: '' }); notice('Project created.'); await refreshAll()
    } catch (e) { fail(e) }
  }

  async function createKey(e: React.FormEvent) {
    e.preventDefault()
    try {
      const res = await api<any>('/v1/admin/keys', { method: 'POST', body: JSON.stringify({ ...newKey, ttl_hours: Number(newKey.ttl_hours) || 0 }) }, token)
      setCreatedSecret(res.key || ''); setNewKey({ project_id: '', name: '', ttl_hours: '720' }); notice('API key created. Copy the secret now; it is shown once.'); await refreshAll()
    } catch (e) { fail(e) }
  }

  async function rotateKey(id: string) {
    try {
      const res = await api<any>(`/v1/admin/keys/${encodeURIComponent(id)}/rotate`, { method: 'POST', body: JSON.stringify({}) }, token)
      setCreatedSecret(res.key || ''); notice(`Key rotated. New key id: ${res.id}. Copy the secret now; it is shown once.`); await refreshAll()
    } catch (e) { fail(e) }
  }

  async function revokeKey(id: string) {
    if (!confirm(`Revoke key ${id}?`)) return
    try { await api(`/v1/admin/keys/${encodeURIComponent(id)}/revoke`, { method: 'POST' }, token); notice('Key revoked.'); await refreshAll() } catch (e) { fail(e) }
  }

  async function createCredential(e: React.FormEvent) {
    e.preventDefault()
    try {
      await api('/v1/admin/credentials', { method: 'POST', body: JSON.stringify(newCred) }, token)
      setNewCred({ project_id: '', provider: '', name: '', secret: '' }); notice('Credential created. Secret is stored encrypted and not shown again.'); await refreshAll()
    } catch (e) { fail(e) }
  }

  async function rotateCredential(id: string) {
    const secret = prompt('Enter new secret value (will be encrypted; not shown again):')
    if (!secret) return
    try { await api(`/v1/admin/credentials/${encodeURIComponent(id)}/rotate`, { method: 'POST', body: JSON.stringify({ secret }) }, token); notice('Credential rotated.'); await refreshAll() } catch (e) { fail(e) }
  }

  async function revokeCredential(id: string) {
    if (!confirm(`Revoke credential ${id}?`)) return
    try { await api(`/v1/admin/credentials/${encodeURIComponent(id)}/revoke`, { method: 'POST' }, token); notice('Credential revoked.'); await refreshAll() } catch (e) { fail(e) }
  }

  async function loadTrace(e: React.FormEvent) {
    e.preventDefault()
    setTrace(null)
    try { setTrace(await api<any>(`/v1/traces/${encodeURIComponent(traceId.trim())}`, {}, token)); notice('Trace loaded.') } catch (e2) { fail(e2) }
  }

  return (
    <div className="min-h-screen">
      <header className="border-b border-slate-800 bg-slate-900/70 backdrop-blur">
        <div className="max-w-7xl mx-auto px-4 py-4 flex items-center justify-between gap-4">
          <div>
            <h1 className="text-xl font-semibold tracking-tight">AI Gateway</h1>
            <p className="text-sm text-slate-400">Admin dashboard for projects, keys, credentials, usage, and traces.</p>
          </div>
          <div className="flex items-center gap-3">
            <span className={`text-xs px-2 py-1 rounded ${health ? 'bg-emerald-900 text-emerald-200' : 'bg-amber-900 text-amber-200'}`}>{health ? 'gateway healthy' : 'health unknown'}</span>
            {authed ? <button onClick={logout} className="px-3 py-2 rounded bg-slate-800 hover:bg-slate-700 text-sm">Log out</button> : null}
          </div>
        </div>
      </header>

      <main className="max-w-7xl mx-auto px-4 py-6 space-y-6">
        {msg && <div className="p-3 rounded bg-emerald-950 border border-emerald-800 text-emerald-200 text-sm">{msg}</div>}
        {err && <div className="p-3 rounded bg-rose-950 border border-rose-800 text-rose-200 text-sm">{err}</div>}
        {createdSecret && (
          <div className="p-4 rounded bg-amber-950 border border-amber-700 text-amber-100">
            <div className="font-medium mb-1">New API key secret (shown once)</div>
            <code className="block break-all text-sm bg-black/30 p-2 rounded">{createdSecret}</code>
            <button className="mt-2 text-xs underline" onClick={() => setCreatedSecret('')}>Dismiss</button>
          </div>
        )}

        {!authed ? (
          <section className="max-w-lg bg-slate-900 border border-slate-800 rounded-lg p-6">
            <h2 className="text-lg font-medium mb-2">Admin login</h2>
            <p className="text-sm text-slate-400 mb-4">Enter the configured admin token. The server creates a session token for this browser session.</p>
            <form onSubmit={login} className="space-y-3">
              <label className="block text-sm">Admin token
                <input className="mt-1 w-full px-3 py-2 rounded bg-slate-950 border border-slate-700" type="password" value={tokenInput} onChange={e => setTokenInput(e.target.value)} required />
              </label>
              <button className="px-4 py-2 rounded bg-sky-600 hover:bg-sky-500 text-sm font-medium" type="submit">Log in</button>
            </form>
          </section>
        ) : (
          <>
            <nav className="flex flex-wrap gap-2">
              {tabs.map(t => (
                <button key={t} onClick={() => setTab(t)} className={`px-3 py-2 rounded text-sm ${tab === t ? 'bg-sky-600 text-white' : 'bg-slate-800 text-slate-300 hover:bg-slate-700'}`}>{t}</button>
              ))}
              <button onClick={() => refreshAll().catch(fail)} className="ml-auto px-3 py-2 rounded text-sm bg-slate-800 hover:bg-slate-700">Refresh</button>
            </nav>

            {tab === 'Overview' && (
              <div className="grid md:grid-cols-2 gap-4">
                <Card title="Gateway health">
                  <pre className="text-xs text-slate-300 overflow-auto">{JSON.stringify(health, null, 2) || 'No health data'}</pre>
                </Card>
                <Card title="Usage summary">
                  {summary ? (
                    <dl className="grid grid-cols-2 gap-3 text-sm">
                      <Stat label="Requests" value={summary.requests} />
                      <Stat label="Total tokens" value={summary.total_tokens} />
                      <Stat label="Prompt tokens" value={summary.prompt_tokens} />
                      <Stat label="Completion tokens" value={summary.completion_tokens} />
                      <Stat label="Estimated cost (minor units)" value={summary.estimated_cost_minor_units} />
                      <Stat label="Priced / unpriced" value={`${summary.priced_requests} / ${summary.unpriced_requests}`} />
                    </dl>
                  ) : <p className="text-sm text-slate-400">No summary available (requires project-scoped key for inference usage; admin view shows stored totals when available).</p>}
                </Card>
                <Card title="Configured models/routes">
                  {models.length > 0 ? (
                    <Table headers={['ID', 'Owned by']}>
                      {models.map((m: any) => (
                        <tr key={m.id} className="border-t border-slate-800">
                          <td className="py-2 pr-3 font-mono text-xs">{m.id}</td>
                          <td className="py-2 pr-3 text-xs text-slate-400">{m.owned_by || '-'}</td>
                        </tr>
                      ))}
                    </Table>
                  ) : <p className="text-sm text-slate-400">No models loaded.</p>}
                </Card>
                <Card title="Operator notes">
                  <ul className="text-sm text-slate-300 space-y-2 list-disc pl-5">
                    <li>Admin endpoints require a configured admin token and session login.</li>
                    <li>API key secrets and provider credentials are shown only at creation/rotation time; stored credentials remain encrypted.</li>
                    <li>Usage export supports server-side project filtering; trace lookup requires a request ID.</li>
                  </ul>
                </Card>
              </div>
            )}

            {tab === 'Projects' && (
              <div className="grid md:grid-cols-2 gap-4">
                <Card title="Create project">
                  <form onSubmit={createProject} className="space-y-3">
                    <Input label="Project ID" value={newProject.id} onChange={v => setNewProject({ ...newProject, id: v })} required />
                    <Input label="Name" value={newProject.name} onChange={v => setNewProject({ ...newProject, name: v })} required />
                    <Btn type="submit">Create project</Btn>
                  </form>
                </Card>
                <Card title="Projects">
                  <Table headers={['ID', 'Name', 'Created']}>
                    {projects.map(p => <tr key={p.id} className="border-t border-slate-800"><td className="py-2 pr-3 font-mono text-xs">{p.id}</td><td className="py-2 pr-3">{p.name}</td><td className="py-2 text-slate-400 text-xs">{fmtDate(p.created_at)}</td></tr>)}
                    {projects.length === 0 && <Empty cols={3} />}
                  </Table>
                </Card>
              </div>
            )}

            {tab === 'Keys' && (
              <div className="space-y-4">
                <Card title="Create API key">
                  <form onSubmit={createKey} className="grid md:grid-cols-4 gap-3 items-end">
                    <Input label="Project ID" value={newKey.project_id} onChange={v => setNewKey({ ...newKey, project_id: v })} required />
                    <Input label="Key name" value={newKey.name} onChange={v => setNewKey({ ...newKey, name: v })} required />
                    <Input label="TTL hours (0 = none)" value={newKey.ttl_hours} onChange={v => setNewKey({ ...newKey, ttl_hours: v })} />
                    <Btn type="submit">Create key</Btn>
                  </form>
                </Card>
                <Card title="API keys">
                  <Table headers={['ID', 'Project', 'Name', 'Prefix', 'Status', 'Expires', 'Actions']}>
                    {keys.map(k => (
                      <tr key={k.id} className="border-t border-slate-800">
                        <td className="py-2 pr-3 font-mono text-xs">{k.id}</td>
                        <td className="py-2 pr-3 font-mono text-xs">{k.project_id}</td>
                        <td className="py-2 pr-3">{k.name}</td>
                        <td className="py-2 pr-3 font-mono text-xs">{k.prefix}</td>
                        <td className="py-2 pr-3">{badge(!k.revoked_at)}</td>
                        <td className="py-2 pr-3 text-xs text-slate-400">{fmtDate(k.expires_at)}</td>
                        <td className="py-2 flex gap-2">
                          {!k.revoked_at && <button className="text-xs px-2 py-1 rounded bg-slate-800 hover:bg-slate-700" onClick={() => rotateKey(k.id)}>Rotate</button>}
                          {!k.revoked_at && <button className="text-xs px-2 py-1 rounded bg-rose-900 hover:bg-rose-800" onClick={() => revokeKey(k.id)}>Revoke</button>}
                        </td>
                      </tr>
                    ))}
                    {keys.length === 0 && <Empty cols={7} />}
                  </Table>
                </Card>
              </div>
            )}

            {tab === 'Credentials' && (
              <div className="space-y-4">
                <Card title="Create provider credential">
                  <form onSubmit={createCredential} className="grid md:grid-cols-2 gap-3">
                    <Input label="Project ID" value={newCred.project_id} onChange={v => setNewCred({ ...newCred, project_id: v })} required />
                    <Input label="Provider (e.g. openai)" value={newCred.provider} onChange={v => setNewCred({ ...newCred, provider: v })} required />
                    <Input label="Name" value={newCred.name} onChange={v => setNewCred({ ...newCred, name: v })} required />
                    <Input label="Secret" value={newCred.secret} onChange={v => setNewCred({ ...newCred, secret: v })} required type="password" />
                    <div className="md:col-span-2"><Btn type="submit">Create credential</Btn></div>
                  </form>
                  <p className="text-xs text-slate-400 mt-3">Secrets are encrypted server-side before storage and are never returned by the API.</p>
                </Card>
                <Card title="Credentials">
                  <Table headers={['ID', 'Project', 'Provider', 'Name', 'Version', 'Status', 'Actions']}>
                    {creds.map(c => (
                      <tr key={c.id} className="border-t border-slate-800">
                        <td className="py-2 pr-3 font-mono text-xs">{c.id}</td>
                        <td className="py-2 pr-3 font-mono text-xs">{c.project_id}</td>
                        <td className="py-2 pr-3">{c.provider}</td>
                        <td className="py-2 pr-3">{c.name}</td>
                        <td className="py-2 pr-3 text-xs">{c.key_version}</td>
                        <td className="py-2 pr-3">{badge(!c.revoked_at)}</td>
                        <td className="py-2 flex gap-2">
                          {!c.revoked_at && <button className="text-xs px-2 py-1 rounded bg-slate-800 hover:bg-slate-700" onClick={() => rotateCredential(c.id)}>Rotate</button>}
                          {!c.revoked_at && <button className="text-xs px-2 py-1 rounded bg-rose-900 hover:bg-rose-800" onClick={() => revokeCredential(c.id)}>Revoke</button>}
                        </td>
                      </tr>
                    ))}
                    {creds.length === 0 && <Empty cols={7} />}
                  </Table>
                </Card>
              </div>
            )}

            {tab === 'Usage' && (
              <Card title="Recent usage records">
                <div className="flex flex-wrap gap-3 mb-4 items-end">
                  <label className="block text-sm">Project ID (server filter)
                    <input className="mt-1 w-56 px-3 py-2 rounded bg-slate-950 border border-slate-700 text-sm" value={usageProjectFilter} onChange={e => setUsageProjectFilter(e.target.value)} placeholder="project id (optional)" />
                  </label>
                  <label className="block text-sm">Filter
                    <input className="mt-1 w-64 px-3 py-2 rounded bg-slate-950 border border-slate-700 text-sm" value={usageFilter} onChange={e => setUsageFilter(e.target.value)} placeholder="project, provider, model, outcome" />
                  </label>
                  <label className="block text-sm">Limit
                    <select className="mt-1 px-3 py-2 rounded bg-slate-950 border border-slate-700 text-sm" value={usageLimit} onChange={e => setUsageLimit(e.target.value)}>
                      {['25','50','100','200'].map(n => <option key={n} value={n}>{n}</option>)}
                    </select>
                  </label>
                  <button onClick={() => refreshAll().catch(fail)} className="px-3 py-2 rounded text-sm bg-slate-800 hover:bg-slate-700">Apply</button>
                  <span className="text-xs text-slate-400 ml-auto">{usage.filter(u => {
                    const q = usageFilter.trim().toLowerCase(); if (!q) return true;
                    return [u.request_id,u.project_id,u.provider,u.model,u.outcome].some(v => (v||'').toLowerCase().includes(q));
                  }).length} shown</span>
                </div>
                <Table headers={['Time', 'Request', 'Project', 'Provider/Model', 'Tokens', 'Cost (minor)', 'Outcome']}>
                  {usage.filter(u => {
                    const q = usageFilter.trim().toLowerCase(); if (!q) return true;
                    return [u.request_id,u.project_id,u.provider,u.model,u.outcome].some(v => (v||'').toLowerCase().includes(q));
                  }).map(u => (
                    <tr key={u.request_id + u.created_at} className="border-t border-slate-800">
                      <td className="py-2 pr-3 text-xs text-slate-400">{fmtDate(u.created_at)}</td>
                      <td className="py-2 pr-3 font-mono text-xs">{u.request_id}</td>
                      <td className="py-2 pr-3 font-mono text-xs">{u.project_id || '-'}</td>
                      <td className="py-2 pr-3 text-xs">{u.provider} / {u.model}</td>
                      <td className="py-2 pr-3 text-xs">{u.total_tokens}</td>
                      <td className="py-2 pr-3 text-xs">{u.cost_known ? u.estimated_cost_minor_units : 'unknown'}</td>
                      <td className="py-2 pr-3 text-xs">{u.outcome}</td>
                    </tr>
                  ))}
                  {usage.filter(u => {
                    const q = usageFilter.trim().toLowerCase(); if (!q) return true;
                    return [u.request_id,u.project_id,u.provider,u.model,u.outcome].some(v => (v||'').toLowerCase().includes(q));
                  }).length === 0 && <Empty cols={7} />}
                </Table>
              </Card>
            )}

            {tab === 'Traces' && (
              <div className="space-y-4">
                <Card title="Trace lookup">
                  <form onSubmit={loadTrace} className="flex gap-3 items-end">
                    <div className="flex-1"><Input label="Request ID" value={traceId} onChange={setTraceId} required /></div>
                    <Btn type="submit">Load trace</Btn>
                  </form>
                </Card>
                <Card title="Trace detail">
                  <pre className="text-xs text-slate-300 overflow-auto whitespace-pre-wrap">{trace ? JSON.stringify(trace, null, 2) : 'No trace loaded.'}</pre>
                </Card>
              </div>
            )}

            {tab === 'Audit' && (
              <Card title="Audit logs">
                <div className="flex flex-wrap gap-3 mb-4 items-end">
                  <label className="block text-sm">Filter
                    <input className="mt-1 w-64 px-3 py-2 rounded bg-slate-950 border border-slate-700 text-sm" value={auditFilter} onChange={e => setAuditFilter(e.target.value)} placeholder="action, project, target" />
                  </label>
                  <label className="block text-sm">Limit
                    <select className="mt-1 px-3 py-2 rounded bg-slate-950 border border-slate-700 text-sm" value={auditLimit} onChange={e => setAuditLimit(e.target.value)}>
                      {['25','50','100','200'].map(n => <option key={n} value={n}>{n}</option>)}
                    </select>
                  </label>
                  <button onClick={() => refreshAll().catch(fail)} className="px-3 py-2 rounded text-sm bg-slate-800 hover:bg-slate-700">Apply</button>
                  <span className="text-xs text-slate-400 ml-auto">{audits.filter(a => { const q=auditFilter.trim().toLowerCase(); if(!q) return true; return [a.action,a.project_id,a.target_type,a.target_id,a.actor_type].some(v => (v||'').toLowerCase().includes(q)); }).length} shown</span>
                </div>
                <Table headers={['Time', 'Action', 'Target', 'Project', 'Actor', 'Metadata']}>
                  {audits.filter(a => { const q=auditFilter.trim().toLowerCase(); if(!q) return true; return [a.action,a.project_id,a.target_type,a.target_id,a.actor_type].some(v => (v||'').toLowerCase().includes(q)); }).map(a => (
                    <tr key={a.id} className="border-t border-slate-800 align-top">
                      <td className="py-2 pr-3 text-xs text-slate-400 whitespace-nowrap">{fmtDate(a.created_at)}</td>
                      <td className="py-2 pr-3 text-xs font-mono">{a.action}</td>
                      <td className="py-2 pr-3 text-xs">{a.target_type}:{a.target_id}</td>
                      <td className="py-2 pr-3 text-xs font-mono">{a.project_id || '-'}</td>
                      <td className="py-2 pr-3 text-xs">{a.actor_type}</td>
                      <td className="py-2 pr-3 text-xs text-slate-400 max-w-md truncate" title={a.metadata_json}>{a.metadata_json}</td>
                    </tr>
                  ))}
                  {audits.filter(a => { const q=auditFilter.trim().toLowerCase(); if(!q) return true; return [a.action,a.project_id,a.target_type,a.target_id,a.actor_type].some(v => (v||'').toLowerCase().includes(q)); }).length === 0 && <Empty cols={6} />}
                </Table>
              </Card>
            )}
          </>
        )}
      </main>
    </div>
  )
}

function Card({ title, children }: { title: string; children: React.ReactNode }) {
  return <section className="bg-slate-900 border border-slate-800 rounded-lg p-5"><h2 className="text-base font-medium mb-4">{title}</h2>{children}</section>
}
function Stat({ label, value }: { label: string; value: React.ReactNode }) {
  return <div><dt className="text-slate-400 text-xs">{label}</dt><dd className="text-lg font-semibold">{value}</dd></div>
}
function Input({ label, value, onChange, required, type = 'text' }: { label: string; value: string; onChange: (v: string) => void; required?: boolean; type?: string }) {
  return <label className="block text-sm">{label}<input className="mt-1 w-full px-3 py-2 rounded bg-slate-950 border border-slate-700 text-sm" value={value} onChange={e => onChange(e.target.value)} required={required} type={type} /></label>
}
function Btn(props: React.ButtonHTMLAttributes<HTMLButtonElement>) {
  return <button {...props} className={"px-4 py-2 rounded bg-sky-600 hover:bg-sky-500 text-sm font-medium " + (props.className || '')} />
}
function Table({ headers, children }: { headers: string[]; children: React.ReactNode }) {
  return <div className="overflow-auto"><table className="w-full text-sm"><thead><tr className="text-left text-slate-400 text-xs">{headers.map(h => <th key={h} className="py-2 pr-3">{h}</th>)}</tr></thead><tbody>{children}</tbody></table></div>
}
function Empty({ cols }: { cols: number }) {
  return <tr><td colSpan={cols} className="py-4 text-slate-500 text-sm">No records.</td></tr>
}
