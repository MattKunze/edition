export function base64UrlToBytes(input: string): Uint8Array {
  const base64 = input.replace(/-/g, '+').replace(/_/g, '/')
  const padded = base64.padEnd(
    base64.length + ((4 - (base64.length % 4)) % 4),
    '=',
  )
  const binary = atob(padded)
  const bytes = new Uint8Array(binary.length)
  for (let i = 0; i < binary.length; i += 1) {
    bytes[i] = binary.charCodeAt(i)
  }
  return bytes
}

export function bytesToBase64Url(bytes: Uint8Array | ArrayBuffer): string {
  const view = bytes instanceof Uint8Array ? bytes : new Uint8Array(bytes)
  let binary = ''
  for (let i = 0; i < view.length; i += 0x8000) {
    binary += String.fromCharCode(...view.subarray(i, i + 0x8000))
  }
  return btoa(binary).replace(/\+/g, '-').replace(/\//g, '_').replace(/=+$/, '')
}

export function isPasskeySupported(): boolean {
  return (
    typeof window !== 'undefined' &&
    Boolean(window.isSecureContext) &&
    typeof window.PublicKeyCredential !== 'undefined' &&
    typeof navigator !== 'undefined' &&
    typeof navigator.credentials?.create === 'function' &&
    typeof navigator.credentials?.get === 'function'
  )
}

export function suggestedPasskeyDeviceName(): string {
  const userAgent = typeof navigator === 'undefined' ? '' : navigator.userAgent
  if (/iPhone/i.test(userAgent)) return 'iPhone'
  if (/iPad/i.test(userAgent)) return 'iPad'
  if (/Macintosh|Mac OS X/i.test(userAgent)) return 'Mac'
  if (/Windows/i.test(userAgent)) return 'Windows PC'
  if (/Linux/i.test(userAgent)) return 'Linux PC'
  return 'This device'
}

interface CreationPublicKey {
  challenge: string
  user: { id: string; [key: string]: unknown }
  excludeCredentials?: Array<{ id: string; [key: string]: unknown }>
  [key: string]: unknown
}

interface RequestPublicKey {
  challenge: string
  allowCredentials?: Array<{ id: string; [key: string]: unknown }>
  [key: string]: unknown
}

function mapRegistrationError(error: unknown): Error {
  if (error instanceof DOMException) {
    if (error.name === 'NotAllowedError') {
      return new Error('Passkey prompt was cancelled.')
    }
    if (error.name === 'InvalidStateError') {
      return new Error('This device already has a passkey registered.')
    }
  }
  return error instanceof Error ? error : new Error(String(error))
}

function mapLoginError(error: unknown): Error {
  if (error instanceof DOMException && error.name === 'NotAllowedError') {
    return new Error('Passkey sign-in was cancelled.')
  }
  return error instanceof Error ? error : new Error(String(error))
}

export async function startPasskeyRegistration(
  options: unknown,
): Promise<Record<string, unknown>> {
  const { publicKey } = options as { publicKey: CreationPublicKey }
  const creationOptions = {
    ...publicKey,
    challenge: base64UrlToBytes(publicKey.challenge),
    user: {
      ...publicKey.user,
      id: base64UrlToBytes(publicKey.user.id),
    },
    excludeCredentials: publicKey.excludeCredentials?.map((credential) => ({
      ...credential,
      id: base64UrlToBytes(credential.id),
    })),
  } as unknown as PublicKeyCredentialCreationOptions

  let credential: Credential | null
  try {
    credential = await navigator.credentials.create({ publicKey: creationOptions })
  } catch (error) {
    throw mapRegistrationError(error)
  }
  if (!credential) {
    throw new Error('Passkey creation did not return a credential.')
  }

  const created = credential as PublicKeyCredential
  const response = created.response as AuthenticatorAttestationResponse
  return {
    id: created.id,
    rawId: bytesToBase64Url(created.rawId),
    type: created.type,
    authenticatorAttachment: created.authenticatorAttachment ?? undefined,
    clientExtensionResults: created.getClientExtensionResults?.() ?? {},
    response: {
      attestationObject: bytesToBase64Url(response.attestationObject),
      clientDataJSON: bytesToBase64Url(response.clientDataJSON),
      transports: response.getTransports?.() ?? undefined,
    },
  }
}

export async function startPasskeyLogin(
  options: unknown,
): Promise<Record<string, unknown>> {
  const { publicKey } = options as { publicKey: RequestPublicKey }
  const requestOptions = {
    ...publicKey,
    challenge: base64UrlToBytes(publicKey.challenge),
    allowCredentials: publicKey.allowCredentials?.map((credential) => ({
      ...credential,
      id: base64UrlToBytes(credential.id),
    })),
  } as unknown as PublicKeyCredentialRequestOptions

  let credential: Credential | null
  try {
    credential = await navigator.credentials.get({ publicKey: requestOptions })
  } catch (error) {
    throw mapLoginError(error)
  }
  if (!credential) {
    throw new Error('Passkey sign-in did not return a credential.')
  }

  const assertion = credential as PublicKeyCredential
  const response = assertion.response as AuthenticatorAssertionResponse
  return {
    id: assertion.id,
    rawId: bytesToBase64Url(assertion.rawId),
    type: assertion.type,
    authenticatorAttachment: assertion.authenticatorAttachment ?? undefined,
    clientExtensionResults: assertion.getClientExtensionResults?.() ?? {},
    response: {
      authenticatorData: bytesToBase64Url(response.authenticatorData),
      clientDataJSON: bytesToBase64Url(response.clientDataJSON),
      signature: bytesToBase64Url(response.signature),
      userHandle: response.userHandle
        ? bytesToBase64Url(response.userHandle)
        : undefined,
    },
  }
}
