FROM ubuntu:24.04
ARG BLENDER=5.3.1
ENV NVIDIA_DRIVER_CAPABILITIES=compute,utility,graphics
RUN apt-get update && apt-get install -y --no-install-recommends ca-certificates curl xz-utils libx11-6 libxi6 libxxf86vm1 libxfixes3 libxrender1 libxkbcommon0 libsm6 libice6 libgl1 libegl1 libgomp1 \
 && rm -rf /var/lib/apt/lists/*
# the download is checked against the list Blender publishes beside it
RUN cd /tmp && base=https://download.blender.org/release/Blender${BLENDER%.*} \
 && curl -fsSLO $base/blender-${BLENDER}-linux-x64.tar.xz && curl -fsSL $base/blender-${BLENDER}.sha256 | grep linux-x64.tar.xz | sha256sum -c - \
 && mkdir /opt/blender && tar -xJf blender-${BLENDER}-linux-x64.tar.xz -C /opt/blender --strip-components=1 \
 && ln -s /opt/blender/blender /usr/local/bin/blender && rm blender-${BLENDER}-linux-x64.tar.xz
