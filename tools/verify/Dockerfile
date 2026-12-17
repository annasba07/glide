FROM debian:trixie-slim@sha256:8aa5a7bf5a1955bddbe7d74fcdd0b91ab30e74362a8b73af672b0481b35b44a0
ENV LANG=C.UTF-8 LC_ALL=C.UTF-8 SAL_USE_VCLPLUGIN=gtk3
RUN apt-get -o Acquire::Retries=3 update && DEBIAN_FRONTEND=noninteractive apt-get -y --no-install-recommends install \
    xvfb x11-utils dbus-x11 openbox firefox-esr fonts-dejavu-core fonts-liberation \
    libreoffice-calc libreoffice-gtk3 libreoffice-script-provider-python python3-uno python3-xlib \
    && useradd -m -u 1000 -s /bin/sh bench
ENV HOME=/home/bench DISPLAY=:77 XDG_RUNTIME_DIR=/run/user/1000
USER 1000:1000
WORKDIR /home/bench
