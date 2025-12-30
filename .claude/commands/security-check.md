---
description: Run a quick security check on the codebase for common vulnerabilities
---

Perform a quick security check on this Go codebase. Check for the following critical security issues:

1. **Path Traversal**: Search for filepath operations and verify proper validation
2. **Timing Attacks**: Check if `crypto/subtle.ConstantTimeCompare` is used for secret comparisons
3. **Input Validation**: Look for missing validation of user inputs (null bytes, control characters, path separators)
4. **Resource Exhaustion**: Find unbounded `io.ReadAll` or missing size limits
5. **Authentication**: Verify auth is enabled by default and no hardcoded credentials exist
6. **File Permissions**: Check if files/directories are created with secure permissions

For each issue found, provide:
- File path and line number (e.g., [file.go:123](file.go#L123))
- Severity (Critical/High/Medium/Low)
- Brief description of the issue
- Quick fix suggestion

Focus on critical and high severity issues only. If no issues are found, confirm the codebase passes the basic security checks.
