# Settings and Run Records carry a format version

`.orka/settings.yaml` starts with `version: 1`, and each Run Record holds its own format version. A change that breaks a format raises its number. orka refuses a version that it does not know, with a clear message, such as "this Run Record was written by a newer orka; upgrade orka". A Run Record matters most here, because copies of orka at different versions share it through the Source.

A later orka will try to migrate old settings when it can, and will guide the person through the change when it cannot do it alone. orka builds that only when a format first changes.

## Considered Options

- **No format versions, only the app version.** Rejected because an old orka could damage a Run Record that a newer orka wrote, with no clear message.
- **A version in the Run Record only.** Rejected so that both formats follow one rule.
