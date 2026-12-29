FROM scratch
COPY --chmod=0555 runtime/ /
ENV PATH=/usr/bin
COPY ca-certificates.crt /etc/ssl/certs/
COPY --chmod=0555 core /core
COPY calendar-dist /web/calendar/
USER 65534:65534
ENTRYPOINT ["/core"]
