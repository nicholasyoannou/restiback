# Security

Please report security problems privately: open the **Security** tab of this repository and choose **Report a vulnerability**. Do not open a public issue for them.

Only the newest release gets fixes.

What Restiback promises:

- Files are encrypted by restic on your PC before they are sent.
- Your backup password is kept in the Windows Credential Manager. It is never written to a settings file or a log, and never put on a command line.
- After the first connection, a storage server with a different identity is refused.
- Offloading removes a folder only after the saved copy was downloaded again and checked, and only if no file changed in the meantime.
- Updates are only installed when you click **Update now**, and only if the file matches the checksum GitHub publishes for it.
