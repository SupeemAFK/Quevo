import { createFileRoute } from '@tanstack/react-router'
import { getCookie } from '@tanstack/react-start/server'
import { SESSION_COOKIE_NAME } from '@/lib/session'

export const Route = createFileRoute('/api/events/queue')({
  server: {
    handlers: {
      GET: async ({ request }) => {
        const headers = new Headers({
          'Cache-Control': 'no-cache, no-transform',
          'X-Accel-Buffering': 'no',
        })
        const token = getCookie(SESSION_COOKIE_NAME)
        if (!token) return new Response(null, { status: 401, headers })

        const baseUrl = (process.env.API_BASE_URL ?? 'http://localhost:8080').replace(/\/$/, '')
        try {
          const upstream = await fetch(`${baseUrl}/api/v1/events/queue`, {
            headers: {
              Accept: 'text/event-stream',
              Authorization: `Bearer ${token}`,
            },
            cache: 'no-store',
            redirect: 'error',
            signal: request.signal,
          })
          const contentType = upstream.headers.get('Content-Type')
          if (contentType) headers.set('Content-Type', contentType)
          return new Response(upstream.body, { status: upstream.status, headers })
        } catch {
          return new Response(null, { status: 503, headers })
        }
      },
    },
  },
})
