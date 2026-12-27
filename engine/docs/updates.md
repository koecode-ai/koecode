# Standalone engine updates

Run `koecode update --check` to inspect availability and `koecode update`
to apply a newer version. A bundled engine updates with its desktop app.
Development builds and engines running with `serve --embedded` disable
standalone updates.

A service can apply an update when idle. A turn waiting for input still
counts as active. A manually started engine needs an explicit update.

The [updater](../internal/updater/) serializes changes with a lock in the
state directory. It verifies the [signed manifest](../packaging/manifest.md)
and downloaded binary before replacement. It keeps the previous executable
and a pending marker while the new build starts. A failed trial can restore
the previous binary. Check the update status before retrying a failed build.
