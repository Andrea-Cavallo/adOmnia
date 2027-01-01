// Hello adOmnia example plugin — JS runtime (goja).
// Exported functions are plugin actions: they receive (args, adomnia) and
// return a JSON-serializable value. Host calls go through the adomnia object
// and are gated by the manifest permissions.
export function greet(args, adomnia) {
  const name = (args && args.name) || 'world'
  adomnia.log.info('greet called for ' + name)
  return { message: 'Hello, ' + name + '!', plugin: adomnia.pluginId }
}
