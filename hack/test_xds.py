#!/Users/xiexianbin/.venv/dev/bin/python3

import grpc
import os
import ssl
import sys


certBytes = None

if os.path.exists('../xds-server.crt'):
    certBytes = open('../xds-server.crt', 'rb').read()
else:
    print('xds-server.crt not found, will try without certificate verification')
    certBytes = None


def test_xds_server():
    """Test the xDS server connection with TLS and certificate verification"""
    try:
        # Create SSL context with server certificate for verification
        # Override hostname since cert is for 'xds-server' but we connect to 'localhost'
        options = [
            ('grpc.ssl_target_name_override', 'xds-server'),
            ('grpc.default_authority', 'xds-server')
        ]

        credentials = grpc.ssl_channel_credentials(
            root_certificates=certBytes,  # Use server cert as trusted root for self-signed certs
            private_key=None,  # Client doesn't need private key for server connection
            certificate_chain=None  # Client doesn't need cert chain for server connection
        )

        # Create gRPC channel with SSL
        channel = grpc.secure_channel('localhost:18000', credentials, options=options)

        # Wait for the channel to be ready (with timeout)
        grpc.channel_ready_future(channel).result(timeout=5)

        print("✅ Successfully connected to xDS server with TLS on port 18000")
        channel.close()
        return True

    except grpc.RpcError as e:
        print(f"❌ gRPC error: {e}")
        return False
    except Exception as e:
        print(f"❌ Connection failed: {e}")
        return False

def test_xds_server_insecure():
    """Test the xDS server connection without TLS"""
    try:
        # Create insecure gRPC channel
        channel = grpc.insecure_channel('localhost:18000')

        # Wait for the channel to be ready (with timeout)
        grpc.channel_ready_future(channel).result(timeout=5)

        print("✅ Successfully connected to xDS server without TLS on port 18000")
        channel.close()
        return True

    except grpc.RpcError as e:
        print(f"❌ gRPC error: {e}")
        return False
    except Exception as e:
        print(f"❌ Connection failed: {e}")
        return False

if __name__ == "__main__":
    print("Testing xDS server...")

    if certBytes:
        print("\n1. Testing TLS connection with certificate verification on port 18000:")
        success_tls = test_xds_server()
        if success_tls:
            print("\n🎉 xDS server is running correctly with TLS!")
            sys.exit(0)
    else:
        print("\n1. Testing connection without TLS on port 18000:")
        success_insecure = test_xds_server_insecure()
        if success_insecure:
            print("\n🎉 xDS server is running correctly without TLS!")
            sys.exit(0)
    print("\n💥 xDS server TLS connection failed")
    sys.exit(1)
