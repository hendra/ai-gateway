import React, { useEffect, useState } from 'react'

type Summary = {
  requests: number
  total_tokens: number
  estimated_cost_minor_units: number
  priced_requests: number
  unpriced_requests: number
}

export function App() {
  const [summary, setSummary] = useState<Summary | null>(null)
  const [error, setError] = useState<string>('')

  useEffect(() => {
    fetch('/v1/usage/summary')
      .then(async (r) => {
        if (!r.ok) throw new Error(`status ${r.status}`)
        return r.json()
      })
      .then(setSummary)
      .catch((e) => setError(String(e)))
  }, [])

  return (
    <main style={{ fontFamily: 'sans-serif', padding: 24, maxWidth: 900, margin: '0 auto' }}>
      <h1>AI Gateway</h1>
      <p>Dashboard scaffold. Connects to local gateway APIs.</p>
      {error && <p>Usage summary unavailable: {error}</p>}
      {summary && (
        <section>
          <h2>Usage</h2>
          <ul>
            <li>Requests: {summary.requests}</li>
            <li>Total tokens: {summary.total_tokens}</li>
            <li>Known cost (minor units): {summary.estimated_cost_minor_units}</li>
            <li>Priced requests: {summary.priced_requests}</li>
            <li>Unpriced requests: {summary.unpriced_requests}</li>
          </ul>
        </section>
      )}
    </main>
  )
}
