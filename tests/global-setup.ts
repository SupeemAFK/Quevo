import { type ChildProcess, execFileSync, spawn } from 'node:child_process'
import { mkdtemp, rm } from 'node:fs/promises'
import { createServer } from 'node:net'
import { tmpdir } from 'node:os'
import { join, resolve } from 'node:path'
import { fileURLToPath } from 'node:url'
import { PostgreSqlContainer } from '@testcontainers/postgresql'
import { GenericContainer, Wait } from 'testcontainers'

const repoRoot = resolve(fileURLToPath(new URL('..', import.meta.url)))
const apiRoot = resolve(repoRoot, 'apps/api')
const webRoot = resolve(repoRoot, 'apps/web')
const processErrors = new WeakMap<ChildProcess, Error>()

export default async function globalSetup() {
  const tempDirectory = await mkdtemp(join(tmpdir(), 'quevo-e2e-'))
  const apiBinary = join(tempDirectory, 'quevo-api')
  let stopPostgres: (() => Promise<void>) | undefined
  let stopObjectStorage: (() => Promise<void>) | undefined
  let databaseURL = ''
  let api: ChildProcess | undefined
  let web: ChildProcess | undefined

  const cleanup = async () => {
    await stopProcess(web)
    await stopProcess(api)
    await stopObjectStorage?.()
    await stopPostgres?.()
    await rm(tempDirectory, { recursive: true, force: true })
  }

  try {
    const apiPort = process.env.QUEVO_E2E_API_PORT ?? '8080'
    const webPort = process.env.QUEVO_E2E_WEB_PORT ?? '3000'
    const postgres = await new PostgreSqlContainer('postgres:17-alpine')
      .withDatabase('quevo_e2e')
      .withUsername('quevo')
      .withPassword('quevo-test')
      .start()
    stopPostgres = () => postgres.stop()
    databaseURL = postgres.getConnectionUri()

    const objectStoragePort = await findFreePort()
    const objectStorage = await new GenericContainer('fsouza/fake-gcs-server:1.56.1')
      .withCommand([
        '-scheme',
        'http',
        '-port',
        '4443',
        '-public-host',
        `127.0.0.1:${objectStoragePort}`,
        '-external-url',
        `http://127.0.0.1:${objectStoragePort}`,
      ])
      .withExposedPorts({ container: 4443, host: objectStoragePort })
      .withWaitStrategy(Wait.forHttp('/storage/v1/b', 4443).forStatusCode(200))
      .start()
    stopObjectStorage = () => objectStorage.stop()
    const objectStorageURL = `http://127.0.0.1:${objectStorage.getMappedPort(4443)}`
    const bucketResponse = await fetch(`${objectStorageURL}/storage/v1/b?project=quevo-e2e`, {
      method: 'POST',
      headers: { 'content-type': 'application/json' },
      body: JSON.stringify({ name: 'quevo-e2e-documents' }),
    })
    if (!bucketResponse.ok) {
      throw new Error(`Could not create the E2E document bucket: ${bucketResponse.status}`)
    }

    const apiEnv = {
      ...process.env,
      PORT: apiPort,
      DATABASE_URL: databaseURL,
      TICKET_DOCUMENTS_BUCKET: 'quevo-e2e-documents',
      STORAGE_EMULATOR_HOST: objectStorageURL,
    }

    execFileSync('go', ['run', './cmd/migrate'], {
      cwd: apiRoot,
      env: apiEnv,
      stdio: 'inherit',
    })
    const seedOutput = execFileSync('go', ['run', './cmd/seed', '-allow-piped-output'], {
      cwd: apiRoot,
      env: apiEnv,
      encoding: 'utf8',
      stdio: ['ignore', 'pipe', 'inherit'],
    })
    const credentials = JSON.parse(seedOutput)
    const customerPassword = credentials['customer@quevo.local']
    const operatorPassword = credentials['operator@quevo.local']
    const managerPassword = credentials['manager@quevo.local']
    if (
      typeof customerPassword !== 'string' ||
      typeof operatorPassword !== 'string' ||
      typeof managerPassword !== 'string'
    ) {
      throw new Error('Seed did not create the demo customer, operator, and manager accounts')
    }

    const handoffOperatorSeed = await postgres.exec([
      'psql',
      '-U',
      'quevo',
      '-d',
      'quevo_e2e',
      '-v',
      'ON_ERROR_STOP=1',
      '-c',
      `WITH recipient AS (
        INSERT INTO users (id, role, display_name, email, password_hash)
        SELECT gen_random_uuid(), 'OPERATOR', 'Handoff Operator', 'handoff-operator@quevo.local', password_hash
        FROM users WHERE email = 'operator@quevo.local'
        RETURNING id
      )
      INSERT INTO operator_services (operator_id, service_id)
      SELECT recipient.id, '10000000-0000-4000-8000-000000000002'::uuid FROM recipient`,
    ])
    if (handoffOperatorSeed.exitCode !== 0) {
      throw new Error(`Could not seed the Lab 7 handoff operator: ${handoffOperatorSeed.stderr}`)
    }

    execFileSync('go', ['build', '-o', apiBinary, './cmd/server'], {
      cwd: apiRoot,
      stdio: 'inherit',
    })

    api = startProcess(apiBinary, [], apiEnv, apiRoot)
    await waitFor(`http://127.0.0.1:${apiPort}/api/v1/health`, api, 'Go API')

    web = startProcess(
      'bun',
      ['--bun', 'x', 'vite', 'dev', '--port', webPort, '--host', '0.0.0.0'],
      {
        ...process.env,
        API_BASE_URL: `http://127.0.0.1:${apiPort}`,
      },
      webRoot,
    )
    await waitFor(`http://127.0.0.1:${webPort}`, web, 'web app')
    process.env.QUEVO_E2E_CUSTOMER_PASSWORD = customerPassword
    process.env.QUEVO_E2E_OPERATOR_PASSWORD = operatorPassword
    process.env.QUEVO_E2E_MANAGER_PASSWORD = managerPassword
    process.env.QUEVO_E2E_DATABASE_URL = databaseURL
  } catch (error) {
    await cleanup()
    throw error
  }

  return cleanup
}

async function findFreePort() {
  const server = createServer()
  await new Promise<void>((resolve, reject) => {
    server.once('error', reject)
    server.listen(0, '127.0.0.1', resolve)
  })
  const address = server.address()
  if (!address || typeof address === 'string') {
    server.close()
    throw new Error('Could not reserve a local port for the E2E document bucket')
  }
  const port = address.port
  await new Promise<void>((resolve, reject) => {
    server.close((error) => (error ? reject(error) : resolve()))
  })
  return port
}

function startProcess(command: string, args: string[], env: NodeJS.ProcessEnv, cwd: string) {
  const child = spawn(command, args, {
    cwd,
    env,
    stdio: 'inherit',
    detached: process.platform !== 'win32',
  })
  child.on('error', (error) => {
    processErrors.set(child, error)
    console.error(`Could not start ${command}:`, error)
  })
  return child
}

async function waitFor(url: string, child: ChildProcess, name: string) {
  const deadline = Date.now() + 120_000

  while (Date.now() < deadline) {
    const spawnError = processErrors.get(child)
    if (spawnError) throw new Error(`${name} failed to start`, { cause: spawnError })
    if (child.exitCode !== null) {
      throw new Error(`${name} exited with code ${child.exitCode} before becoming ready`)
    }

    try {
      const response = await fetch(url)
      if (response.ok) return
    } catch {
      // Keep waiting while the process starts.
    }

    await new Promise((resolve) => setTimeout(resolve, 300))
  }

  throw new Error(`${name} did not become ready at ${url}`)
}

async function stopProcess(child?: ChildProcess) {
  if (!child || child.exitCode !== null || child.signalCode !== null || !child.pid) return
  const pid = child.pid

  const signal = process.platform === 'win32' ? child.kill.bind(child) : (name: NodeJS.Signals) => {
    try {
      process.kill(-pid, name)
      return true
    } catch {
      return false
    }
  }

  signal('SIGTERM')
  await new Promise<void>((resolve) => {
    const timeout = setTimeout(resolve, 5_000)
    child.once('exit', () => {
      clearTimeout(timeout)
      resolve()
    })
  })

  if (child.exitCode === null && child.signalCode === null) signal('SIGKILL')
}
