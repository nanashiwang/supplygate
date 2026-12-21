-- A Google identity is never a Gemini API project or a billable connection.
-- Migration 143 also requires identity links to have no stored grant.
ALTER TABLE supplier_oauth_links DROP CONSTRAINT IF EXISTS supplier_oauth_links_platform_check;
ALTER TABLE supplier_oauth_links ADD CONSTRAINT supplier_oauth_links_platform_check
    CHECK (platform IN ('openai', 'anthropic') OR (platform = 'gemini' AND mode = 'identity'));
