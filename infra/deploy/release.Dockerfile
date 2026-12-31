# The release bundle: the few files a server needs for one version. They travel inside the release, as an image,
# never over SSH. Build context: a folder that holds exactly these files.
FROM scratch
COPY . /release/
