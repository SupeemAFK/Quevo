export const QUEUE_REFRESH_INTERVAL_MS = 10_000

export function automaticRefreshOptions(
  pageActive: boolean,
  interval: number | false = QUEUE_REFRESH_INTERVAL_MS,
) {
  const refetchInterval: number | false = pageActive ? interval : false
  return {
    refetchInterval,
    refetchIntervalInBackground: false,
    refetchOnWindowFocus: true,
    refetchOnReconnect: true,
  }
}
