package local.pcdeck.tablet;

import android.app.admin.DeviceAdminReceiver;

/** Android lets only a "device admin" switch the screen off. This one may do that and nothing else. */
public class Admin extends DeviceAdminReceiver { }
