-- Seed users for local development.
--
-- JWT secret: kycflow-dev-secret-change-in-prod  (set JWT_SECRET env var)
-- Tokens include exp=2099-12-31 (Unix 4102444800) so AuthMiddleware's
-- WithExpirationRequired() is satisfied without a real TTL concern in dev.
--
-- User token (role=user, user_id=a0000000-0000-0000-0000-000000000001):
--   eyJhbGciOiJIUzI1NiIsInR5cCI6IkpXVCJ9.eyJleHAiOjQxMDI0NDQ4MDAsInJvbGUiOiJ1c2VyIiwidXNlcl9pZCI6ImEwMDAwMDAwLTAwMDAtMDAwMC0wMDAwLTAwMDAwMDAwMDAwMSJ9.Uw3w918bw2MVaL-ydZpBhq99GnMizywB1PfwGXTt76c
--
-- Reviewer token (role=reviewer, user_id=b0000000-0000-0000-0000-000000000002):
--   eyJhbGciOiJIUzI1NiIsInR5cCI6IkpXVCJ9.eyJleHAiOjQxMDI0NDQ4MDAsInJvbGUiOiJyZXZpZXdlciIsInVzZXJfaWQiOiJiMDAwMDAwMC0wMDAwLTAwMDAtMDAwMC0wMDAwMDAwMDAwMDIifQ.yrPEUjsftyPZfrpMKoMM_SDsFMSeknbbmYIAkcb1xP4

INSERT INTO users (id, email, role) VALUES
    ('a0000000-0000-0000-0000-000000000001', 'user@kycflow.local', 'user'),
    ('b0000000-0000-0000-0000-000000000002', 'reviewer@kycflow.local', 'reviewer')
ON CONFLICT (id) DO NOTHING;
