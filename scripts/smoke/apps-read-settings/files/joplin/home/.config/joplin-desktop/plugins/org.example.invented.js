/* joplin-manifest:
{
  "manifest_version": 1,
  "id": "org.example.invented",
  "app_min_version": "2.8",
  "version": "1.0.0",
  "name": "Invented plugin",
  "description": "A plugin that does nothing",
  "author": "nobody",
  "homepage_url": "https://example.org",
  "repository_url": "https://example.org",
  "keywords": []
}
*/
joplin.plugins.register({
  onStart: async function () {
    console.info('the invented plugin runs');
  },
});
