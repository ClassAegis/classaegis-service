// SPDX-License-Identifier: AGPL-3.0-only
module.exports = {
  ok: true,
  data: {
    connected: true,
    abilityAlive: true,
    capabilities: [
      'AV_STATUS', 'AV_SCAN', 'AV_DB_INFO', 'AV_DB_UPDATE', 'AV_QUARANTINE_LIST',
      'CLEAN_STATUS', 'CLEAN_SCAN', 'CLEAN_RUN',
      'POPUP_STATUS', 'POPUP_SET_ENABLED', 'POPUP_GET_EVENTS',
      'SOFTWARE_LIST', 'SOFTWARE_OPEN', 'SOFTWARE_UNINSTALL',
      'DEVICE_INFO', 'PROC_LIST', 'WOL_ARP', 'SYSTEM_RESTORE',
      'SEND_MESSAGE', 'MESSAGE_STATUS', 'MESSAGE_CLOSE',
    ],
    health: { audio: '可用', clamav: '已就绪' },
  },
}
