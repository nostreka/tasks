import { describe, expect, it } from 'vitest'

import * as devEnvironment from './dev-environment'

const { createDevChildEnvironment, devDaemonCommand } = devEnvironment

describe('createDevChildEnvironment', () => {
  it('replaces inherited daemon targets with isolated development paths', () => {
    const environment = createDevChildEnvironment(
      {
        PATH: '/example/bin',
        HOME: '/example/home',
        SystemRoot: 'C:\\Windows',
        TEMP: '/example/tmp',
        NTSK_DSN: 'postgres://daemon.example/kata',
        NTSK_DB: '/var/lib/tasks.db',
        NTSK_SERVER: 'https://daemon.example',
        NTSK_WORKSPACE: '/srv/example-workspace',
        NTSK_CONFIG: '/srv/kata/config.toml',
        NTSK_AUTH_TOKEN: 'secret-value',
        NTSK_WEB_PUBLIC_ORIGIN: 'https://daemon.example',
        NTSK_TRUST_PRIVATE_NETWORK: '1',
        NTSK_ALLOW_UNAUTHENTICATED_PRIVATE_NETWORK_WRITES: '1',
        DATABASE_URL: 'postgres://daemon.example/production',
        HTTP_PROXY: 'http://proxy.example:8080',
        EXAMPLE_SERVICE_TOKEN: 'service-secret',
        PORT: '8080',
      },
      {
        home: '/tmp/kata-web/home',
        workspace: '/tmp/kata-web/workspace',
        database: '/tmp/kata-web/home/tasks.db',
      },
    )

    expect(environment).toEqual({
      PATH: '/example/bin',
      HOME: '/example/home',
      SystemRoot: 'C:\\Windows',
      TEMP: '/example/tmp',
      NTSK_HOME: '/tmp/kata-web/home',
      NTSK_DB: '/tmp/kata-web/home/tasks.db',
      NTSK_WORKSPACE: '/tmp/kata-web/workspace',
      NTSK_AUTHOR: 'user-a',
    })
  })
})

describe('devDaemonCommand', () => {
  it('binds the Windows shared daemon listener to the selected backend port', () => {
    expect(devDaemonCommand('kata.exe', 43127, 'win32')).toEqual([
      'kata.exe',
      'daemon',
      'start',
      '--foreground',
      '--listen',
      '127.0.0.1:43127',
    ])
  })
})

describe('developmentKataBuildArguments', () => {
  it('compiles the development daemon with Kit telemetry disabled', () => {
    const helper = (devEnvironment as Record<string, unknown>).developmentKataBuildArguments

    expect(helper).toBeTypeOf('function')
    expect((helper as (binary: string) => string[])('/tmp/kata')).toEqual([
      'build',
      '-tags',
      'kit_posthog_disabled',
      '-trimpath',
      '-buildvcs=false',
      '-o',
      '/tmp/kata',
      './cmd/ntsk',
    ])
  })
})
