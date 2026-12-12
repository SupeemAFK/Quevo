import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { createFileRoute, redirect } from '@tanstack/react-router'
import { Building2 } from 'lucide-react'
import { useState } from 'react'
import { AuthenticatedShell } from '@/components/authenticated-shell'
import { FeedbackMessage, LoadingMessage } from '@/components/feedback-message'
import { ManagerOperations } from '@/components/manager-operations'
import { ManagerQueuesCounters } from '@/components/manager-queues-counters'
import { ManagerServiceCatalog } from '@/components/manager-service-catalog'
import { ManagerServiceFeedback } from '@/components/manager-service-feedback'
import { ManagerServiceRequestForm } from '@/components/manager-service-request-form'
import { ManagerServiceSummary } from '@/components/manager-service-summary'
import { PageHeading } from '@/components/page-heading'
import { ManagerTicketHistory } from '@/components/ticket-history'
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from '@/components/ui/select'
import { getCurrentUser } from '@/lib/auth'
import {
  assignableOperatorsOptions,
  createManagedCounter,
  createManagedQueue,
  createManagedService,
  type ManagedService,
  managedBranchesOptions,
  managedBranchQueuesOptions,
  managedCountersOptions,
  managedServicesOptions,
  setCounterAssignments,
  setQueueAssignments,
  setQueueJoinControl,
  updateManagedCounter,
  updateManagedQueue,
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
  const [queueNotice, setQueueNotice] = useState('')
  const [queueError, setQueueError] = useState('')
  const branchID = selectedBranchID || branches.data?.[0]?.id || ''
  const selectedBranch = branches.data?.find((branch) => branch.id === branchID)
  const services = useQuery(managedServicesOptions(branchID))
  const queues = useQuery(managedBranchQueuesOptions(branchID))
  const counters = useQuery(managedCountersOptions(branchID))
  const operators = useQuery(assignableOperatorsOptions(branchID))

  const save = useMutation({
    mutationFn: async (run: () => Promise<unknown>) => run(),
    onMutate: () => {
      setNotice('')
      setError('')
    },
    onSuccess: async () => {
      await Promise.all([
        queryClient.invalidateQueries({ queryKey: managedServicesOptions(branchID).queryKey }),
        queryClient.invalidateQueries({ queryKey: managedBranchQueuesOptions(branchID).queryKey }),
      ])
      setNotice('Service catalog saved.')
    },
    onError: (cause) =>
      setError(cause instanceof Error ? cause.message : 'Could not save the service catalog.'),
  })

  const queueCounterSave = useMutation({
    mutationFn: async (run: () => Promise<unknown>) => run(),
    onMutate: () => {
      setQueueNotice('')
      setQueueError('')
    },
    onSuccess: async () => {
      await Promise.all([
        queryClient.invalidateQueries({ queryKey: ['manager', branchID, 'queues'] }),
        queryClient.invalidateQueries({ queryKey: managedCountersOptions(branchID).queryKey }),
        queryClient.invalidateQueries({ queryKey: assignableOperatorsOptions(branchID).queryKey }),
      ])
      setQueueNotice('Queue and counter configuration saved.')
    },
    onError: (cause) =>
      setQueueError(cause instanceof Error ? cause.message : 'Could not save queue configuration.'),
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
              <Select onValueChange={setSelectedBranchID} value={branchID}>
                <SelectTrigger className="min-w-56" id="manager-branch">
                  <SelectValue />
                </SelectTrigger>
                <SelectContent>
                  {branches.data.map((branch) => (
                    <SelectItem key={branch.id} value={branch.id}>
                      {branch.name}
                    </SelectItem>
                  ))}
                </SelectContent>
              </Select>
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

        {branchID && !services.isPending && !services.isError ? (
          <ManagerQueuesCounters
            branchName={selectedBranch?.name ?? 'this branch'}
            branchTimezone={selectedBranch?.timezone ?? 'UTC'}
            onSetJoinControl={(queue, paused, reason, resumeLocalAt) =>
              queueCounterSave.mutate(() =>
                setQueueJoinControl({
                  data: { branchId: branchID, queueId: queue.id, paused, reason, resumeLocalAt },
                }),
              )
            }
            busy={queueCounterSave.isPending}
            counters={counters.data ?? []}
            error={queueError}
            notice={queueNotice}
            onCreateCounter={(name) =>
              queueCounterSave.mutate(() =>
                createManagedCounter({ data: { branchId: branchID, name } }),
              )
            }
            onCreateQueue={(serviceId, name) =>
              queueCounterSave.mutate(() =>
                createManagedQueue({ data: { branchId: branchID, serviceId, name } }),
              )
            }
            onSetCounterAssignments={(counter, queueIds, operatorIds) =>
              queueCounterSave.mutate(() =>
                setCounterAssignments({
                  data: { branchId: branchID, counterId: counter.id, queueIds, operatorIds },
                }),
              )
            }
            onSetQueueOperators={(queue, operatorIds) =>
              queueCounterSave.mutate(() =>
                setQueueAssignments({
                  data: { branchId: branchID, queueId: queue.id, operatorIds },
                }),
              )
            }
            onUpdateCounter={(counter, name, active) =>
              queueCounterSave.mutate(() =>
                updateManagedCounter({
                  data: { branchId: branchID, counterId: counter.id, name, active },
                }),
              )
            }
            onUpdateQueue={(queue, name, active) =>
              queueCounterSave.mutate(() =>
                updateManagedQueue({
                  data: { branchId: branchID, queueId: queue.id, name, active },
                }),
              )
            }
            operators={operators.data ?? []}
            queues={queues.data ?? []}
            services={services.data ?? []}
          />
        ) : null}
        {branchID ? (
          <ManagerOperations
            key={`operations-${branchID}`}
            branchId={branchID}
            managerId={user.id}
          />
        ) : null}
        {branchID && services.data ? (
          <ManagerServiceRequestForm
            key={`request-form-${branchID}`}
            branchId={branchID}
            managerId={user.id}
            services={services.data}
          />
        ) : null}
        {branchID && services.data ? (
          <ManagerServiceSummary
            key={`summary-${branchID}`}
            managerId={user.id}
            branchId={branchID}
            services={services.data}
          />
        ) : null}
        {branchID && services.data ? (
          <ManagerServiceFeedback
            key={`feedback-${branchID}`}
            branchId={branchID}
            managerId={user.id}
            services={services.data}
          />
        ) : null}
        {branchID ? (
          <ManagerTicketHistory
            key={`history-${branchID}`}
            branchId={branchID}
            managerId={user.id}
          />
        ) : null}
      </div>
    </AuthenticatedShell>
  )
}
