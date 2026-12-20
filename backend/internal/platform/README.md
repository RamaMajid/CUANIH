# Backend platform package

Reserved for shared platform concerns:
- configuration
- database connection and migrations
- request IDs and structured logging
- authentication integration
- tenant context
- authorization policy
- audit event publishing

Do not put domain business logic here. Add each concern with tests and a documented security model.
