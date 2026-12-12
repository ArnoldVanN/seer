import { createMDX } from 'fumadocs-mdx/next';

const withMDX = createMDX();

/** @type {import('next').NextConfig} */
const config = {
  // Static export, served by nginx (see Dockerfile).
  output: 'export',
  reactStrictMode: true,
  // Don't let `next dev` write an AGENTS.md here.
  agentRules: false,
  experimental: { agentUpgrade: false },
};

export default withMDX(config);
