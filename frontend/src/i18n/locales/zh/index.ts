import adminAccessKeys from './adminAccessKeys'
import mcp from './mcp'
import landing from './landing'
import common from './common'
import dashboard from './dashboard'
import channelMonitorV2 from './channelMonitorV2'
import batchImage from './batchImage'
import admin from './admin'
import misc from './misc'
import invoice from './invoice'
import modelQuality from './modelQuality'
import qqBot from './qqBot'
import qqCommunity from './qqCommunity'
import lottery from './lottery'
import checkin from './checkin'
import monitorDisplay from './monitorDisplay'
import activities from './activities'

export default {
  adminAccessKeys,
  mcp,
  ...landing,
  ...common,
  ...dashboard,
  ...channelMonitorV2,
  ...batchImage,
  admin,
  ...misc,
  ...invoice,
  ...modelQuality,
  ...qqBot,
  ...qqCommunity,
  ...lottery,
  ...checkin,
  ...monitorDisplay,
  activities,
}
