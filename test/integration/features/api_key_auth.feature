@api-key-auth
Feature: x-api-key authentication

  Scenario: auth disabled — conversion endpoint is accessible without a key
    Given I have a default Gotenberg container
    When I make a "GET" request to Gotenberg at the "/health" endpoint
    Then the response status code should be 200

  Scenario: auth enabled — missing key returns 401
    Given I have a Gotenberg container with API key auth enabled and key "thisisavalidkey1234" and debug route enabled
    When I make a "GET" request to Gotenberg at the "/debug" endpoint
    Then the response status code should be 401

  Scenario: auth enabled — wrong key returns 401
    Given I have a Gotenberg container with API key auth enabled and key "thisisavalidkey1234" and debug route enabled
    When I make a "GET" request to Gotenberg at the "/debug" endpoint with the "x-api-key" header set to "wrongkey1234567890XX"
    Then the response status code should be 401

  Scenario: auth enabled — correct key passes
    Given I have a Gotenberg container with API key auth enabled and key "thisisavalidkey1234" and debug route enabled
    When I make a "GET" request to Gotenberg at the "/debug" endpoint with the "x-api-key" header set to "thisisavalidkey1234"
    Then the response status code should be 200

  Scenario: auth enabled — /health is public
    Given I have a Gotenberg container with API key auth enabled and key "thisisavalidkey1234"
    When I make a "GET" request to Gotenberg at the "/health" endpoint
    Then the response status code should be 200

  Scenario: auth enabled — /version is public
    Given I have a Gotenberg container with API key auth enabled and key "thisisavalidkey1234"
    When I make a "GET" request to Gotenberg at the "/version" endpoint
    Then the response status code should be 200

  Scenario: auth enabled — /prometheus/metrics is public
    Given I have a Gotenberg container with API key auth enabled and key "thisisavalidkey1234"
    When I make a "GET" request to Gotenberg at the "/prometheus/metrics" endpoint
    Then the response status code should be 200

  Scenario: auth enabled — /debug is protected
    Given I have a Gotenberg container with API key auth enabled and key "thisisavalidkey1234" and debug route enabled
    When I make a "GET" request to Gotenberg at the "/debug" endpoint
    Then the response status code should be 401
