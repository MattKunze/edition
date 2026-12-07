import rawVersion from '../../../VERSION?raw'

export const APP_VERSION = rawVersion.trim() || 'dev'
export const APP_VERSION_TAG = APP_VERSION.startsWith('v')
  ? APP_VERSION
  : `v${APP_VERSION}`
