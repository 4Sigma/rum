# Rum Project Scaffold Configuration

This directory contains templates for generating a complete Go project structure.

## Template Variables

The templates use Go's text/template syntax. Available variables:

- `{{.Module}}` - Go module path (e.g., github.com/user/myapp)
- `{{.AppName}}` - Application name
- `{{.AppDescription}}` - Short description
- `{{.AppLongDescription}}` - Long description
- `{{.DBUser}}` - Database user
- `{{.DBPassword}}` - Database password
- `{{.DBName}}` - Database name
- `{{.JWTSecret}}` - JWT secret key
- `{{.License}}` - License type

## Generated Structure

```
myapp/
├── cmd/
│   ├── root.go              # Root CLI command
│   ├── serve.go             # HTTP server command
│   └── config.go            # Config display command
├── internal/
│   ├── apps/
│   │   └── web/
│   │       └── server.go    # HTTP server setup
│   ├── config/
│   │   └── config.go        # Configuration management
│   ├── domain/
│   │   ├── user.go          # User domain model
│   │   ├── auth_context.go  # Authentication context
│   │   └── pagination.go    # Pagination utilities
│   ├── http/
│   │   ├── controller/
│   │   │   └── base.go      # Base controller
│   │   └── middleware/
│   │       ├── common.go    # Common middleware
│   │       └── healthcheck.go
│   ├── repository/
│   │   ├── interfaces.go    # Repository interfaces
│   │   └── postgresql/
│   │       ├── connection.go
│   │       ├── user.go      # User repository
│   │       └── migration/
│   │           └── 001_init_db.sql
│   └── service/
│       ├── user.go          # User service
│       └── services.go      # Service aggregator
├── main.go                  # Application entry point
├── config.yaml              # Configuration file
├── Dockerfile               # Production container
├── Dockerfile.dev           # Development container
├── go.mod                   # Go module file
├── .gitignore
└── README.md
```

## Usage

To use these templates with rum:

1. Configure `rum.yaml`:

```yaml
scaffold:
  enabled: true
  template_dir: "templates/project"
  output_dir: "../myapp"
  variables:
    Module: "github.com/user/myapp"
    AppName: "myapp"
    AppDescription: "My awesome application"
    AppLongDescription: "A comprehensive application built with Go"
    DBUser: "myuser"
    DBPassword: "mypassword"
    DBName: "mydb"
    JWTSecret: "your-secret-key"
    License: "MIT"
```

2. Run scaffold command:

```bash
rum scaffold
```

This will generate a complete project structure with all files properly configured.

## Extending Templates

You can add new templates by:

1. Creating new `.tmpl` files in this directory
2. Using the same variable syntax: `{{.VariableName}}`
3. Organizing files to mirror the desired output structure

## Template Best Practices

- Use meaningful variable names
- Provide sensible defaults in config
- Keep domain logic generic
- Add comments for complex sections
- Follow Go conventions
