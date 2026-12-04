# VM Console and Admin Tabs Implementation Plan

1. Verify a browser regression for multiple admin pages, page state, and VM management links. Adapt Ell Admin's navigation state and adjacent-tab behavior to the existing hash router and shadcn sidebar; retain tabs per browser tab and suspend background requests with React Activity.
2. Add a narrow VM console use case and short-lived access grants. Test that grants see exactly one VM and its own tasks, remain separate from admin credentials, and can be revoked. Add authenticated grant management and a dedicated guest API.
3. Build the MMUI-inspired shared console and wire the admin VM list and guest entry to it. Add browser coverage for both entrances and power-task feedback. Build and verify the embedded assets and Go service before publishing.
