import { loadConfig } from './config.js'
import { createAgentServer } from './server.js'

try {
  const config = loadConfig()
  const server = createAgentServer(config)
  server.on('error', () => {
    console.error('Pi Agent could not listen on its configured address.')
    process.exitCode = 1
  })
  server.listen(config.port, config.host, () => console.log('Pi Agent listening on port', config.port))
} catch {
  console.error('Could not load Pi Agent configuration.')
  process.exitCode = 1
}
