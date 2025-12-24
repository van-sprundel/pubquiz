# Use the official Bun image
FROM oven/bun:1-slim AS base

# Set working directory
WORKDIR /usr/src/app
RUN mkdir -p /usr/src/app/data && chown -R bun:bun /usr/src/app/data

# Install dependencies
COPY package.json bun.lockb* ./
RUN bun install --frozen-lockfile

# Copy the rest of the application source
COPY . .

# Build the SvelteKit app
RUN bun run build

# Expose the port the app runs on
EXPOSE 3000

# Set body size limit for file uploads (50MB)
ENV BODY_SIZE_LIMIT=52428800

# Set the entrypoint to run the production server
CMD ["bun", "run", "start"]
