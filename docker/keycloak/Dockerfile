# Quantify identity platform image.
# Pinned Keycloak release; realm and theme are baked in so Compose and Helm
# run the same artifact.
FROM quay.io/keycloak/keycloak:26.8.1

ENV KC_HEALTH_ENABLED=true \
    KC_METRICS_ENABLED=true \
    KC_DB=postgres

COPY realm-quantify.json /opt/keycloak/data/import/realm-quantify.json
COPY themes/quantify /opt/keycloak/themes/quantify
COPY --chmod=0755 bootstrap.sh /opt/keycloak/bootstrap.sh

# Build the optimized server image once; startup uses --optimized.
RUN /opt/keycloak/bin/kc.sh build

ENTRYPOINT ["/opt/keycloak/bin/kc.sh"]
CMD ["start", "--optimized", "--import-realm"]
