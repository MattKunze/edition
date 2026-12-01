import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import {
  base64UrlToBytes,
  bytesToBase64Url,
  isPasskeySupported,
  startPasskeyLogin,
  startPasskeyRegistration,
  suggestedPasskeyDeviceName,
} from './webauthn'

function buffer(...values: number[]): ArrayBuffer {
  return Uint8Array.from(values).buffer
}

function installSecureContext(value: boolean): void {
  Object.defineProperty(window, 'isSecureContext', {
    configurable: true,
    value,
  })
}

function installCredentials(container: Partial<CredentialsContainer>): void {
  Object.defineProperty(navigator, 'credentials', {
    configurable: true,
    value: container,
  })
}

function installUserAgent(value: string): void {
  Object.defineProperty(navigator, 'userAgent', {
    configurable: true,
    value,
  })
}

function registrationOptions() {
  return {
    publicKey: {
      challenge: 'AQID',
      rp: { name: 'Edition' },
      user: { id: 'BAUG', name: 'jesse', displayName: 'Jesse' },
      pubKeyCredParams: [{ type: 'public-key', alg: -7 }],
      excludeCredentials: [
        { id: 'BwgJ', type: 'public-key', transports: ['internal'] },
      ],
      timeout: 60000,
    },
  }
}

function loginOptions() {
  return {
    publicKey: {
      challenge: 'CQoL',
      allowCredentials: [{ id: 'DA0O', type: 'public-key' }],
      rpId: 'localhost',
      timeout: 60000,
    },
  }
}

function attestationCredential(): PublicKeyCredential {
  return {
    id: 'credential-id',
    rawId: buffer(1, 2, 3),
    type: 'public-key',
    authenticatorAttachment: null,
    getClientExtensionResults: () => ({ credProps: { rk: true } }),
    response: {
      attestationObject: buffer(4, 5),
      clientDataJSON: buffer(6, 7),
      getTransports: () => ['internal', 'hybrid'],
    },
  } as unknown as PublicKeyCredential
}

function assertionCredential(userHandle: ArrayBuffer | null): PublicKeyCredential {
  return {
    id: 'login-id',
    rawId: buffer(9),
    type: 'public-key',
    authenticatorAttachment: 'platform',
    getClientExtensionResults: () => ({}),
    response: {
      authenticatorData: buffer(10, 11),
      clientDataJSON: buffer(12),
      signature: buffer(13, 14),
      userHandle,
    },
  } as unknown as PublicKeyCredential
}

const originalCredentials = Object.getOwnPropertyDescriptor(
  navigator,
  'credentials',
)
const originalUserAgent = Object.getOwnPropertyDescriptor(navigator, 'userAgent')
const originalSecureContext = Object.getOwnPropertyDescriptor(
  window,
  'isSecureContext',
)
const originalPublicKeyCredential = Object.getOwnPropertyDescriptor(
  window,
  'PublicKeyCredential',
)

function restoreProperty(
  target: object,
  key: string,
  descriptor: PropertyDescriptor | undefined,
): void {
  if (descriptor) {
    Object.defineProperty(target, key, descriptor)
  } else {
    delete (target as Record<string, unknown>)[key]
  }
}

describe('base64url helpers', () => {
  it('round-trips arbitrary bytes', () => {
    const bytes = new Uint8Array([0, 1, 2, 250, 251, 252, 253, 254, 255])
    expect(base64UrlToBytes(bytesToBase64Url(bytes))).toEqual(bytes)
  })

  it('encodes without padding and with URL-safe characters', () => {
    expect(bytesToBase64Url(new Uint8Array([251, 255, 254]))).toBe('-__-')
    expect(bytesToBase64Url(new Uint8Array())).toBe('')
  })

  it('accepts an ArrayBuffer', () => {
    expect(bytesToBase64Url(buffer(1, 2, 3))).toBe('AQID')
  })

  it('decodes padded and unpadded input', () => {
    expect(base64UrlToBytes('AQID')).toEqual(new Uint8Array([1, 2, 3]))
    expect(base64UrlToBytes('AQ==')).toEqual(new Uint8Array([1]))
    expect(base64UrlToBytes('')).toEqual(new Uint8Array())
  })
})

describe('isPasskeySupported', () => {
  beforeEach(() => {
    Object.defineProperty(window, 'PublicKeyCredential', {
      configurable: true,
      value: function PublicKeyCredential() {},
    })
    installCredentials({
      create: vi.fn(),
      get: vi.fn(),
    })
  })

  afterEach(() => {
    restoreProperty(navigator, 'credentials', originalCredentials)
    restoreProperty(navigator, 'userAgent', originalUserAgent)
    restoreProperty(window, 'isSecureContext', originalSecureContext)
    restoreProperty(
      window,
      'PublicKeyCredential',
      originalPublicKeyCredential,
    )
  })

  it('returns false on insecure HTTP', () => {
    installSecureContext(false)
    expect(isPasskeySupported()).toBe(false)
  })

  it('returns true with a secure context and both credential methods', () => {
    installSecureContext(true)
    expect(isPasskeySupported()).toBe(true)
  })

  it('returns false when PublicKeyCredential is missing', () => {
    installSecureContext(true)
    delete (window as unknown as Record<string, unknown>).PublicKeyCredential
    expect(isPasskeySupported()).toBe(false)
  })

  it('returns false when credentials.create is unavailable', () => {
    installSecureContext(true)
    installCredentials({ get: vi.fn() })
    expect(isPasskeySupported()).toBe(false)
  })

  it('returns false when credentials.get is unavailable', () => {
    installSecureContext(true)
    installCredentials({ create: vi.fn() })
    expect(isPasskeySupported()).toBe(false)
  })
})

describe('suggestedPasskeyDeviceName', () => {
  afterEach(() => {
    restoreProperty(navigator, 'userAgent', originalUserAgent)
  })

  it.each([
    ['Mozilla/5.0 (iPhone; CPU iPhone OS 18_0 like Mac OS X)', 'iPhone'],
    ['Mozilla/5.0 (iPad; CPU OS 18_0 like Mac OS X)', 'iPad'],
    ['Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7)', 'Mac'],
    ['Mozilla/5.0 (Windows NT 10.0; Win64; x64)', 'Windows PC'],
    ['Mozilla/5.0 (X11; Linux x86_64)', 'Linux PC'],
    ['SomeOtherAgent', 'This device'],
  ])('labels %s as %s', (userAgent, expected) => {
    installUserAgent(userAgent)
    expect(suggestedPasskeyDeviceName()).toBe(expected)
  })
})

describe('startPasskeyRegistration', () => {
  afterEach(() => {
    restoreProperty(navigator, 'credentials', originalCredentials)
    restoreProperty(window, 'isSecureContext', originalSecureContext)
    restoreProperty(
      window,
      'PublicKeyCredential',
      originalPublicKeyCredential,
    )
  })

  it('converts options to bytes and serializes the credential', async () => {
    installSecureContext(true)
    const create = vi.fn().mockResolvedValue(attestationCredential())
    installCredentials({ create })

    const result = await startPasskeyRegistration(registrationOptions())

    const [creationArg] = create.mock.calls[0] as [
      { publicKey: PublicKeyCredentialCreationOptions },
    ]
    const { publicKey } = creationArg
    expect(publicKey.challenge).toEqual(new Uint8Array([1, 2, 3]))
    expect(publicKey.user.id).toEqual(new Uint8Array([4, 5, 6]))
    expect(publicKey.user.name).toBe('jesse')
    expect(publicKey.excludeCredentials?.[0].id).toEqual(
      new Uint8Array([7, 8, 9]),
    )
    expect(publicKey.timeout).toBe(60000)

    expect(result).toMatchObject({
      id: 'credential-id',
      rawId: 'AQID',
      type: 'public-key',
      clientExtensionResults: { credProps: { rk: true } },
      response: {
        attestationObject: 'BAU',
        clientDataJSON: 'Bgc',
        transports: ['internal', 'hybrid'],
      },
    })
    expect(result.authenticatorAttachment).toBeUndefined()
  })

  it('throws when the browser returns no credential', async () => {
    installSecureContext(true)
    installCredentials({ create: vi.fn().mockResolvedValue(null) })

    await expect(startPasskeyRegistration(registrationOptions())).rejects.toThrow(
      'Passkey creation did not return a credential.',
    )
  })

  it('maps NotAllowedError to a cancelled prompt message', async () => {
    installSecureContext(true)
    installCredentials({
      create: vi
        .fn()
        .mockRejectedValue(new DOMException('cancelled', 'NotAllowedError')),
    })

    await expect(startPasskeyRegistration(registrationOptions())).rejects.toThrow(
      'Passkey prompt was cancelled.',
    )
  })

  it('maps InvalidStateError to an already-registered message', async () => {
    installSecureContext(true)
    installCredentials({
      create: vi
        .fn()
        .mockRejectedValue(new DOMException('exists', 'InvalidStateError')),
    })

    await expect(startPasskeyRegistration(registrationOptions())).rejects.toThrow(
      'This device already has a passkey registered.',
    )
  })
})

describe('startPasskeyLogin', () => {
  afterEach(() => {
    restoreProperty(navigator, 'credentials', originalCredentials)
    restoreProperty(window, 'isSecureContext', originalSecureContext)
    restoreProperty(
      window,
      'PublicKeyCredential',
      originalPublicKeyCredential,
    )
  })

  it('converts options to bytes and serializes the assertion', async () => {
    installSecureContext(true)
    const get = vi.fn().mockResolvedValue(assertionCredential(null))
    installCredentials({ get })

    const result = await startPasskeyLogin(loginOptions())

    const [requestArg] = get.mock.calls[0] as [
      { publicKey: PublicKeyCredentialRequestOptions },
    ]
    expect(requestArg.publicKey.challenge).toEqual(new Uint8Array([9, 10, 11]))
    expect(requestArg.publicKey.allowCredentials?.[0].id).toEqual(
      new Uint8Array([12, 13, 14]),
    )
    expect(requestArg.publicKey.rpId).toBe('localhost')

    expect(result).toMatchObject({
      id: 'login-id',
      rawId: 'CQ',
      type: 'public-key',
      authenticatorAttachment: 'platform',
      clientExtensionResults: {},
      response: {
        authenticatorData: 'Cgs',
        clientDataJSON: 'DA',
        signature: 'DQ4',
      },
    })
    expect(result.response).toMatchObject({ userHandle: undefined })
  })

  it('serializes a non-null userHandle as base64url', async () => {
    installSecureContext(true)
    installCredentials({
      get: vi.fn().mockResolvedValue(assertionCredential(buffer(15))),
    })

    const result = await startPasskeyLogin(loginOptions())

    expect(result.response).toMatchObject({ userHandle: 'Dw' })
  })

  it('maps NotAllowedError to a cancelled sign-in message', async () => {
    installSecureContext(true)
    installCredentials({
      get: vi
        .fn()
        .mockRejectedValue(new DOMException('cancelled', 'NotAllowedError')),
    })

    await expect(startPasskeyLogin(loginOptions())).rejects.toThrow(
      'Passkey sign-in was cancelled.',
    )
  })
})
