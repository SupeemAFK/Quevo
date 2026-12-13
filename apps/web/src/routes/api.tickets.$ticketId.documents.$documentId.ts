import { createFileRoute } from '@tanstack/react-router'
import { getCookie } from '@tanstack/react-start/server'
import { SESSION_COOKIE_NAME } from '@/lib/session'

export const Route = createFileRoute('/api/tickets/$ticketId/documents/$documentId')({
  server: {
    handlers: {
      GET: async ({ params }) => {
        const headers = new Headers({
          'Cache-Control': 'private, no-store',
          'X-Content-Type-Options': 'nosniff',
        })
        const token = getCookie(SESSION_COOKIE_NAME)
        if (!token) return new Response(null, { status: 401, headers })
        const baseUrl = (process.env.API_BASE_URL ?? 'http://localhost:8080').replace(/\/$/, '')
        try {
          const ticketId = encodeURIComponent(params.ticketId)
          const documentId = encodeURIComponent(params.documentId)
          const upstream = await fetch(
            `${baseUrl}/api/v1/tickets/${ticketId}/documents/${documentId}`,
            {
              headers: { Authorization: `Bearer ${token}` },
              cache: 'no-store',
              redirect: 'error',
            },
          )
          for (const name of ['Content-Type', 'Content-Disposition']) {
            const value = upstream.headers.get(name)
            if (value) headers.set(name, value)
          }
          return new Response(upstream.body, { status: upstream.status, headers })
        } catch {
          return new Response(null, { status: 503, headers })
        }
      },
    },
  },
})
