-- What the device says about itself (mDNS), next to its model.
ALTER TABLE devices ADD COLUMN said_name TEXT NOT NULL DEFAULT '';
ALTER TABLE devices ADD COLUMN said_kind TEXT NOT NULL DEFAULT ''; -- from a service that only one kind of device offers
