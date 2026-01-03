# Contributing to Massive Storage

Thank you for considering contributing to Massive Storage! This document provides guidelines and instructions for contributing to the project.

## Table of Contents

- [Code of Conduct](#code-of-conduct)
- [Getting Started](#getting-started)
- [Development Workflow](#development-workflow)
- [Testing](#testing)
- [Coding Standards](#coding-standards)
- [Submitting Changes](#submitting-changes)
- [Reporting Bugs](#reporting-bugs)
- [Feature Requests](#feature-requests)

## Code of Conduct

This project and everyone participating in it is governed by our commitment to creating a welcoming and inclusive environment. Please be respectful and constructive in your interactions.

## Getting Started

### Prerequisites

- Go 1.23.0 or later
- Docker and Docker Compose (for integration tests)
- Git

### Setting Up Your Development Environment

1. **Fork the repository** on GitHub

2. **Clone your fork**:

   ```bash
   git clone https://github.com/YOUR_USERNAME/massive-storage.git
   cd massive-storage
   ```

3. **Add the upstream repository**:

   ```bash
   git remote add upstream https://github.com/kamijin-fanta/massive-storage.git
   ```

4. **Install dependencies**:

   ```bash
   go mod download
   ```

5. **Build the project**:

   ```bash
   make build
   ```

6. **Run tests** to verify everything is working:
   ```bash
   make test-unit
   ```

## Development Workflow

### Creating a New Branch

Always create a new branch for your work:

```bash
git checkout -b feature/your-feature-name
# or
git checkout -b fix/issue-description
```

Branch naming conventions:

- `feature/` - New features
- `fix/` - Bug fixes
- `docs/` - Documentation changes
- `refactor/` - Code refactoring
- `test/` - Test improvements

### Making Changes

1. Make your changes in your feature branch
2. Write or update tests as needed
3. Ensure all tests pass: `make test-unit`
4. Run integration tests if applicable: `make test-integration`
5. Update documentation if needed

### Keeping Your Fork Updated

Regularly sync your fork with the upstream repository:

```bash
git fetch upstream
git checkout main
git merge upstream/main
git push origin main
```

## Testing

We maintain different levels of testing:

### Unit Tests

Run unit tests for all packages:

```bash
make test-unit
```

Run tests for a specific package:

```bash
go test ./pkg/storage/...
```

### Integration Tests

**LocalFS Integration Tests** (no external dependencies):

```bash
make test-integration-local
```

**Full Integration Tests** (requires TiKV and SeaweedFS):

```bash
make test-integration
```

**Distributed Storage Tests**:

```bash
make test-integration-distributed
```

### Writing Tests

- Place test files next to the code they test with `_test.go` suffix
- Follow table-driven test patterns where appropriate
- Use descriptive test names that explain what is being tested
- Mock external dependencies when possible
- Integration tests should be tagged with `//go:build integration`

Example test structure:

```go
func TestBucketOperations(t *testing.T) {
    tests := []struct {
        name    string
        input   string
        want    string
        wantErr bool
    }{
        {
            name:    "valid bucket name",
            input:   "my-bucket",
            want:    "my-bucket",
            wantErr: false,
        },
        // Add more test cases...
    }

    for _, tt := range tests {
        t.Run(tt.name, func(t *testing.T) {
            // Test implementation
        })
    }
}
```

## Coding Standards

### Go Code Style

- Follow standard Go formatting: `gofmt` and `goimports`
- Run the linter before submitting: `make lint`
- Follow [Effective Go](https://golang.org/doc/effective_go) guidelines
- Write clear, self-documenting code with appropriate comments

### Code Organization

```
pkg/
├── s3/           # S3 API handlers
├── storage/      # Storage abstraction layer
│   ├── meta/     # Metadata stores
│   └── blob/     # Blob stores
├── integration/  # Integration tests
└── config/       # Configuration management
```

### Documentation

- Add GoDoc comments for all exported functions, types, and packages
- Keep comments up-to-date with code changes
- Update README.md if adding new features
- Add design documents in `issues/` for significant changes

### Error Handling

- Return errors instead of panicking
- Wrap errors with context: `fmt.Errorf("failed to do X: %w", err)`
- Use custom error types for specific error conditions
- Log errors at appropriate levels

## Submitting Changes

### Before Submitting

1. Ensure all tests pass:

   ```bash
   make test-unit
   make test-integration
   ```

2. Run the linter:

   ```bash
   make lint
   ```

3. Update documentation if needed

4. Commit your changes with clear, descriptive messages:
   ```bash
   git commit -m "Add feature: description of what was added"
   ```

### Pull Request Process

1. **Push your branch** to your fork:

   ```bash
   git push origin feature/your-feature-name
   ```

2. **Create a Pull Request** on GitHub from your fork to the main repository

3. **Fill out the PR template** with:

   - Description of changes
   - Related issue numbers (if applicable)
   - Testing performed
   - Breaking changes (if any)

4. **Respond to feedback** from reviewers promptly

5. **Keep your PR updated** with the latest changes from main:
   ```bash
   git fetch upstream
   git rebase upstream/main
   git push --force-with-lease origin feature/your-feature-name
   ```

### Commit Message Guidelines

Follow the conventional commits format:

```
type(scope): short description

Longer description if needed.

Fixes #123
```

Types:

- `feat`: New feature
- `fix`: Bug fix
- `docs`: Documentation changes
- `style`: Code formatting (no functional changes)
- `refactor`: Code refactoring
- `test`: Adding or updating tests
- `chore`: Maintenance tasks

Examples:

```
feat(s3): add support for DeleteObjects operation
fix(storage): resolve race condition in multipart upload
docs: update installation instructions
test(integration): add tests for versioning operations
```

## Reporting Bugs

### Before Reporting

1. Check if the issue already exists in [GitHub Issues](https://github.com/kamijin-fanta/massive-storage/issues)
2. Verify the bug exists in the latest version
3. Collect relevant information (logs, configuration, steps to reproduce)

### Creating a Bug Report

Include:

- **Description**: Clear description of the bug
- **Steps to Reproduce**: Detailed steps to reproduce the issue
- **Expected Behavior**: What you expected to happen
- **Actual Behavior**: What actually happened
- **Environment**:
  - OS and version
  - Go version
  - Storage mode (local/distributed)
  - Relevant configuration
- **Logs**: Relevant error messages or logs
- **Additional Context**: Any other relevant information

## Feature Requests

We welcome feature requests! Please:

1. Check if a similar feature request exists
2. Create a new issue with the `enhancement` label
3. Describe:
   - The problem your feature would solve
   - Your proposed solution
   - Alternative solutions you've considered
   - Any relevant examples or use cases

## Questions?

If you have questions about contributing:

- Check the [documentation](docs/)
- Review existing [issues](https://github.com/kamijin-fanta/massive-storage/issues)
- Create a new issue with the `question` label

---

Thank you for contributing to Massive Storage!
