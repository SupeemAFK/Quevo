import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { createFileRoute, redirect } from '@tanstack/react-router'
import { Building2 } from 'lucide-react'
import { useState } from 'react'
import { AuthenticatedShell } from '@/components/authenticated-shell'
import { FeedbackMessage, LoadingMessage } from '@/components/feedback-message'
import { ManagerServiceCatalog } from '@/components/manager-service-catalog'
import { PageHeading } from '@/components/page-heading'
import { getCurrentUser } from '@/lib/auth'
import {
  createManagedService,
  type ManagedService,
  managedBranchesOptions,
  managedServicesOptions,
  updateManagedService,
} from '@/lib/manager'

export const Route = createFileRoute('/manager')({
  beforeLoad: async () => {
    const user = await getCurrentUser()
    if (!user) throw redirect({ to: '/login' })
    if (user.role !== 'BRANCH_MANAGER') throw redirect({ to: '/' })
    return { user }
  },
  component: ManagerPage,
})

function ManagerPage() {
  const { user } = Route.useRouteContext()
  const queryClient = useQueryClient()
  const branches = useQuery(managedBranchesOptions)
  const [selectedBranchID, setSelectedBranchID] = useState('')
  const [notice, setNotice] = useState('')
  const [error, setError] = useState('')
  const branchID = selectedBranchID || branches.data?.[0]?.id || ''
  const selectedBranch = branches.data?.find((branch) => branch.id === branchID)
  const services = useQuery(managedServicesOptions(branchID))

  const save = useMutation({
    mutationFn: async (run: () => Promise<unknown>) => run(),
    onMutate: () => {
      setNotice('')
      setError('')
    },
    onSuccess: async () => {
      await queryClient.invalidateQueries({
        queryKey: managedServicesOptions(branchID).queryKey,
      })
      setNotice('Service catalog saved.')
    },
    onError: (cause) =>
      setError(cause instanceof Error ? cause.message : 'Could not save the service catalog.'),
  })

  function updateService(service: ManagedService, name: string, active: boolean) {
    if (!branchID) return
    save.mutate(() =>
      updateManagedService({
        data: { branchId: branchID, serviceId: service.id, name, active },
      }),
    )
  }

  return (
    <AuthenticatedShell currentSection="manager" user={user}>
      <div className="space-y-8">
        <header className="flex flex-wrap items-end justify-between gap-5">
          <div>
            <p className="mb-3 text-xs font-semibold uppercase tracking-[0.14em] text-muted-foreground">
              Branch manager
            </p>
            <PageHeading className="flex items-center gap-3 text-3xl font-semibold tracking-tight">
              <Building2 aria-hidden="true" size={25} />
              Branch setup
            </PageHeading>
            <p className="mt-2 max-w-2xl text-muted-foreground">
              Maintain the services customers can join at your assigned branch.
            </p>
          </div>
          {branches.data && branches.data.length > 1 ? (
            <label className="grid gap-1.5 text-sm font-medium" htmlFor="manager-branch">
              Branch
              <select
                className="min-h-11 min-w-56 rounded-md border border-input bg-card px-3 text-sm"
                id="manager-branch"
                onChange={(event) => setSelectedBranchID(event.target.value)}
                value={branchID}
              >
                {branches.data.map((branch) => (
                  <option key={branch.id} value={branch.id}>
                    {branch.name}
                  </option>
                ))}
              </select>
            </label>
          ) : selectedBranch ? (
            <p className="text-sm text-muted-foreground">{selectedBranch.name}</p>
          ) : null}
        </header>

        {branches.isPending ? <LoadingMessage>Loading managed branches…</LoadingMessage> : null}
        {branches.isError ? (
          <FeedbackMessage kind="error">{branches.error.message}</FeedbackMessage>
        ) : null}
        {branches.data?.length === 0 ? (
          <p className="border-y py-5 text-sm text-muted-foreground">
            No branch is assigned to your manager account.
          </p>
        ) : null}
        {services.isPending && branchID ? (
          <LoadingMessage>Loading the service catalog…</LoadingMessage>
        ) : null}
        {services.isError ? (
          <FeedbackMessage kind="error">{services.error.message}</FeedbackMessage>
        ) : null}

        {branchID && !services.isPending && !services.isError ? (
          <ManagerServiceCatalog
            branchName={selectedBranch?.name ?? 'this branch'}
            busy={save.isPending}
            error={error}
            notice={notice}
            onCreate={(name) =>
              save.mutate(() => createManagedService({ data: { branchId: branchID, name } }))
            }
            onUpdate={updateService}
            services={services.data ?? []}
          />
        ) : null}
      </div>
    </AuthenticatedShell>
  )
}
