# Security Policy

## Security Features

### 1. Authentication

By default, authentication is **enabled** if credentials are provided. This follows the secure-by-default principle.

**Configuration:**
- Set `ACCESS_KEY` and `SECRET_KEY` environment variables
- Or configure them in `config.json`
- Authentication can be explicitly disabled by setting `ENABLE_AUTH=false` (not recommended for production)

### 2. Path Traversal Protection

The application implements multiple layers of protection against path traversal attacks:

- Input validation for bucket names and object keys
- Rejection of `..`, absolute paths, and path separators in bucket names
- Path canonicalization and boundary checking
- Verification that all resolved paths remain within the data directory

### 3. Input Validation

All user inputs undergo strict validation:

- Bucket names: No path separators, no leading/trailing dots, no control characters
- Object keys: No path traversal sequences, no null bytes, limited control characters
- File sizes: Maximum object size enforced (default: 5GB)

### 4. Timing Attack Prevention

Signature verification uses constant-time comparison (`crypto/subtle.ConstantTimeCompare`) to prevent timing attacks.

### 5. Information Disclosure Prevention

- Authentication errors don't distinguish between invalid keys and invalid signatures
- Error messages don't leak internal paths or sensitive details
- Stack traces are not exposed to clients

### 6. Resource Exhaustion Protection

- Maximum object size limit (configurable, default: 5GB)
- Content-Length header is required for uploads
- File size validation before processing

### 7. File System Security

- All directories and files created with restrictive permissions (0700 for directories, 0600 for files)
- Prevents unauthorized access from other users on the system

## Configuration

### Using Environment Variables

```bash
export DATA_DIR="./data"
export LISTEN_ADDR=":8080"
export ACCESS_KEY="your-secure-access-key"
export SECRET_KEY="your-secure-secret-key"
export ENABLE_AUTH="true"
export MAX_OBJECT_SIZE="5368709120"  # 5GB in bytes
```

### Using Configuration File

Create a `config.json` file (see `config.example.json`):

```json
{
  "DataDir": "./data",
  "ListenAddr": ":8080",
  "AccessKey": "your-access-key",
  "SecretKey": "your-secret-key",
  "EnableAuth": true,
  "MaxObjectSize": 5368709120
}
```

Set the config file path:
```bash
export CONFIG_FILE="config.json"
```

**Important:** Ensure `config.json` has restrictive permissions:
```bash
chmod 600 config.json
```

## Security Best Practices

### 1. Never Use Default Credentials

- Generate strong, unique access keys and secret keys
- Use a password manager or secrets management system
- Rotate credentials regularly

### 2. Enable Authentication in Production

- Always set `ENABLE_AUTH=true` in production environments
- Never expose the service without authentication on public networks

### 3. Use HTTPS/TLS

This application doesn't include built-in TLS support. Use a reverse proxy (nginx, Caddy, etc.) to provide TLS:

```nginx
server {
    listen 443 ssl http2;
    server_name storage.example.com;

    ssl_certificate /path/to/cert.pem;
    ssl_certificate_key /path/to/key.pem;

    location / {
        proxy_pass http://localhost:8080;
        proxy_set_header Host $host;
        proxy_set_header X-Real-IP $remote_addr;
    }
}
```

### 4. Restrict File System Permissions

- Ensure the data directory is owned by the application user
- Set `chmod 700` on the data directory
- Run the application as a non-root user

### 5. Network Security

- Bind to localhost (`127.0.0.1:8080`) if using a reverse proxy
- Use firewall rules to restrict access
- Consider network segmentation

### 6. Monitoring and Logging

- Monitor authentication failures
- Log suspicious access patterns
- Set up alerts for unusual activity

### 7. Regular Updates

- Keep Go runtime updated
- Review dependencies for vulnerabilities
- Apply security patches promptly

## Vulnerability Disclosure

If you discover a security vulnerability, please:

1. **DO NOT** open a public issue
2. Email the security issue to the maintainers
3. Include detailed steps to reproduce
4. Allow reasonable time for a fix before public disclosure

## Security Audit

The codebase has been audited for common vulnerabilities including:

- CWE-22: Path Traversal
- CWE-20: Improper Input Validation
- CWE-208: Timing Attack
- CWE-200: Information Exposure
- CWE-306: Missing Authentication
- CWE-400: Resource Exhaustion
- CWE-732: Incorrect Permission Assignment

To run a security audit using the built-in skill:

```bash
# Use the security-audit skill in Claude Code
/skill security-audit
```

## Known Limitations

1. **No Built-in TLS**: Must use a reverse proxy for HTTPS
2. **No Rate Limiting**: Implement at reverse proxy or firewall level
3. **No Account Management**: Single set of credentials per instance
4. **No Audit Logging**: Application logs are basic; consider external logging
5. **No Object Versioning**: Overwrites are not versioned
6. **No Encryption at Rest**: Objects stored in plaintext on disk

## Secure Deployment Checklist

- [ ] Strong, unique credentials configured
- [ ] Authentication enabled (`ENABLE_AUTH=true`)
- [ ] TLS/HTTPS configured via reverse proxy
- [ ] Firewall rules configured
- [ ] Data directory permissions set to 0700
- [ ] Config file permissions set to 0600
- [ ] Application running as non-root user
- [ ] Monitoring and logging enabled
- [ ] Regular backups configured
- [ ] Security updates plan in place
